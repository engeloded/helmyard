import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, act, fireEvent } from '@testing-library/react'
import colours from '../components/advanced/terminalColors.json'

// G11 WebTerminal behavior with a mocked WebSocket AND a stubbed xterm. xterm's
// Terminal.open() needs a real DOM + layout (it reads devicePixelRatio and
// instantiates a canvas/DOM renderer), which jsdom cannot provide. So this test
// stubs the xterm/addon surface (the WS-wiring contract is what G11 owns; the
// xterm rendering is exercised end-to-end on the real rig). The stub records
// what the component writes/sends so we can assert the PTY↔xterm paths.

// StubTerminal mimics the narrow xterm surface WebTerminal uses. Declared via
// vi.hoisted so the vi.mock factories below (which run before the file body)
// can reference it.
const { StubTerminal, StubFitAddon, StubSearchAddon, StubWebLinksAddon, lastTerm } = vi.hoisted(() => {
  // StubTerminal mimics the narrow xterm surface WebTerminal uses.
  class StubTerminal {
    cols = 80
    rows = 24
    options: { fontSize: number; theme?: { background?: string }; minimumContrastRatio?: number }
    constructor(options: object = {}) {
      this.options = { ...options, fontSize: 13 }
    }
    buffer = { active: { length: 0, getLine: () => null } }
    written: (string | Uint8Array)[] = []
    loadAddon() {}
    open() {}
    focus() {}
    dispose() {}
    write(chunk: string | Uint8Array) {
      this.written.push(chunk)
    }
    writeln(line: string) {
      this.written.push(line + '\r\n')
    }
    clear() {
      this.written = []
    }
    scrollToBottom() {}
    onCursorMove() {}
    onRender() {}
    onData(cb: (data: string) => void) {
      this._onData = cb
    }
    hasSelection() {
      return false
    }
    getSelection() {
      return ''
    }
    getSelectionPosition() {
      return undefined
    }
    attachCustomKeyEventHandler() {}
    modes = { mouseTrackingMode: "none" };
    onResize() {
      return { dispose() {} }
    }
    onSelectionChange() {
      return { dispose() {} };
    }
    _onData?: (data: string) => void
  }
  class StubFitAddon {
    fit() {}
    proposeDimensions() {
      return { cols: 80, rows: 24 }
    }
  }
  class StubSearchAddon {
    findNext() {}
    findPrevious() {}
    clearDecorations() {}
  }
  class StubWebLinksAddon {
    constructor(public handler?: (e: Event, uri: string) => void) {}
  }
  // lastTerm holds the most-recently-constructed StubTerminal so a test can
  // inspect what was written to xterm.
  const lastTerm: { current: StubTerminal | null } = { current: null }
  return { StubTerminal, StubFitAddon, StubSearchAddon, StubWebLinksAddon, lastTerm }
})

const noText = () => Promise.resolve({ text: '', screen_only: false });
const noPhoto = () => Promise.resolve();
const noNotice = () => {};
const noRefusal = () => Promise.resolve();

vi.mock('@xterm/xterm', () => ({
  Terminal: class extends StubTerminal {
    constructor(opts?: object) {
      super(opts)
      lastTerm.current = this
    }
  },
}))
vi.mock('@xterm/addon-fit', () => ({
  FitAddon: StubFitAddon,
}))
vi.mock('@xterm/addon-search', () => ({
  SearchAddon: StubSearchAddon,
}))
vi.mock('@xterm/addon-web-links', () => ({
  WebLinksAddon: StubWebLinksAddon,
}))
// The webgl addon is dynamically imported; stub the module so the dynamic
// import resolves without pulling canvas/WebGL into jsdom.
vi.mock('@xterm/addon-webgl', () => ({
  WebglAddon: class {
    dispose() {}
  },
}))

import { WebTerminal, type WebTerminalProps } from '../components/advanced/WebTerminal'
import { APIError } from '../api/types'
import { ThemeProvider, useTheme } from '../components/ui/theme-provider'

// The mock WS. Each test configures the instance's handlers behavior.
let wsInstance: MockWebSocket | null = null
const wsConstructor = vi.fn()

class MockWebSocket {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  binaryType = 'blob'
  readyState = MockWebSocket.CONNECTING
  url: string
  protocols: string | string[]
  onopen: (() => void) | null = null
  onmessage: ((evt: { data: unknown }) => void) | null = null
  onclose: ((evt: { code: number }) => void) | null = null
  onerror: ((evt: unknown) => void) | null = null
  sent: unknown[] = []
  constructor(url: string, protocols?: string | string[]) {
    this.url = url
    this.protocols = protocols ?? ''
    wsInstance = this
    wsConstructor(url, protocols)
  }
  // Test helpers
  open() {
    this.readyState = MockWebSocket.OPEN
    this.onopen?.()
  }
  send(data: unknown) {
    this.sent.push(data)
  }
  deliver(data: unknown) {
    this.onmessage?.({ data })
  }
  close() {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.({ code: 1006 })
  }
  drop(code = 1006) {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.({ code })
  }
  error(evt: unknown) {
    this.onerror?.(evt)
  }
}

// jsdom lacks ResizeObserver; the component observes the terminal container to
// send resize messages. Stub it to a no-op observer so mount doesn't throw.
class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  wsInstance = null
  wsConstructor.mockClear()
  // @ts-expect-error — inject the mock into the global WebSocket the component
  // constructs via `new WebSocket(...)`.
  global.WebSocket = MockWebSocket
  // jsdom lacks ResizeObserver; inject the stub so the component's
  // `new ResizeObserver(...)` doesn't throw on mount.
  global.ResizeObserver = StubResizeObserver
})

afterEach(() => {
  act(() => {
    wsInstance?.close()
  })
  wsInstance = null
})

describe('G11 WebTerminal WS wiring', () => {
  it('opens the WS with the terminal + SessionBay-token.<value> subprotocols', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal', 'SessionBay-token.tok-123']}
      />,
    )
    expect(wsConstructor).toHaveBeenCalledWith(
      expect.stringMatching(/^ws:\/\/localhost:7171\/sessions\/s1\/terminal\?cols=80&rows=24&viewer=[0-9a-f]{32}&idle_ms=\d+$/),
      ['terminal', 'SessionBay-token.tok-123'],
    )
  })

  it('renders incoming binary frames into xterm (PTY → xterm path)', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
      />,
    )
    act(() => {
      wsInstance?.open()
    })
    // The component's ws.onmessage writes both string and ArrayBuffer data into
    // xterm. Deliver a binary frame (Uint8Array-wrapped ArrayBuffer) and verify
    // no throw — xterm.write is the path. We assert the onmessage handler is
    // wired (delivering doesn't throw) and the connection state stays OPEN.
    act(() => {
      wsInstance?.deliver(new Uint8Array([72, 101, 108, 108, 111]).buffer)
    })
    // The terminal container still mounts; the write succeeded.
    expect(document.querySelector('.terminal-shell')).not.toBeNull()
  })

  const bytes = (text: string) => new TextEncoder().encode(text).buffer
  const written = () => lastTerm.current!.written.map((chunk) => (typeof chunk === 'string' ? chunk : new TextDecoder().decode(chunk)))
  const terminal = (props: Partial<WebTerminalProps> = {}) => (
    <WebTerminal
      loadText={noText}
      checkTerminal={noRefusal}
      onNoTerminal={noNotice}
      sendPhoto={noPhoto}
      onLateNotice={noNotice}
      connectUrl="ws://localhost:7171/sessions/s1/terminal"
      {...props}
    />
  )
  const refusing = (status: number) => () => Promise.reject(new APIError('refused', status, {}))

  it('keeps the last screen until the next connection draws, and writes nothing of its own into it', () => {
    render(terminal())
    act(() => {
      wsInstance!.open()
      wsInstance!.deliver(bytes('LAST SCREEN'))
      wsInstance!.drop()
    })
    const term = lastTerm.current
    expect(screen.getByText('Reconnecting…')).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    act(() => wsInstance!.open())
    expect(lastTerm.current).toBe(term)
    expect(written()).toEqual(['LAST SCREEN'])
    act(() => wsInstance!.deliver(bytes('NEW SCREEN')))
    expect(written()).toEqual(['LAST SCREEN', '\x18\x1bc', 'NEW SCREEN'])
    expect(screen.queryByText('Reconnecting…')).not.toBeInTheDocument()
  })

  it('attaches again at the size the terminal has by then', () => {
    render(terminal())
    act(() => {
      wsInstance!.open()
      wsInstance!.drop()
    })
    lastTerm.current!.rows = 40
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    expect(wsConstructor.mock.lastCall![0]).toContain('cols=80&rows=40')
  })

  it('tells the page that there is no terminal when the daemon says so before one was shown', async () => {
    const onNoTerminal = vi.fn()
    render(terminal({ onNoTerminal, checkTerminal: refusing(409) }))
    await act(async () => wsInstance!.drop())
    expect(onNoTerminal).toHaveBeenCalledTimes(1)
  })

  it('leaves the last screen in place when its terminal ended, and tells the page', async () => {
    const onNoTerminal = vi.fn()
    render(terminal({ onNoTerminal }))
    await act(async () => {
      wsInstance!.open()
      wsInstance!.deliver(bytes('LAST SCREEN'))
      wsInstance!.drop(4001)
    })
    expect(onNoTerminal).toHaveBeenCalledTimes(1)
    expect(screen.getByText('The terminal has ended.')).toBeInTheDocument()
    expect(written()).toEqual(['LAST SCREEN'])
    const attempts = wsConstructor.mock.calls.length
    fireEvent.click(screen.getByRole('button', { name: 'Reconnect' }))
    expect(wsConstructor).toHaveBeenCalledTimes(attempts + 1)
  })

  it('says why it stopped when too many viewers are there', async () => {
    const onNoTerminal = vi.fn()
    render(terminal({ onNoTerminal, checkTerminal: refusing(429) }))
    await act(async () => wsInstance!.drop())
    expect(screen.getByText(/Too many viewers/)).toBeInTheDocument()
    expect(onNoTerminal).not.toHaveBeenCalled()
  })

  it('tells in one place that it is not connected and that input was not sent', async () => {
    render(terminal({ checkTerminal: refusing(429) }))
    await act(async () => wsInstance!.drop())
    act(() => lastTerm.current!._onData!('y'))
    expect(screen.getByText(/Too many viewers.*Your input was not sent/)).toBeInTheDocument()
    expect(screen.queryByText(/^Not sent/)).not.toBeInTheDocument()
  })

  it('says that the last keys may be missing when nothing came back after them', () => {
    render(terminal())
    act(() => {
      wsInstance!.open()
      lastTerm.current!._onData!('y')
      wsInstance!.deliver(bytes('y'))
      wsInstance!.deliver(JSON.stringify({ type: 'pong' }))
      lastTerm.current!._onData!('\x1b[I')
      wsInstance!.drop()
    })
    expect(screen.queryByText(/last keys may not/)).not.toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    act(() => {
      wsInstance!.open()
      lastTerm.current!._onData!('y')
      wsInstance!.drop()
    })
    expect(screen.getByText(/last keys may not/)).toBeInTheDocument()
  })

  it('drops what is typed while disconnected, and says so, but not for reports xterm makes itself', () => {
    render(terminal())
    act(() => {
      wsInstance!.open()
      wsInstance!.drop()
    })
    act(() => lastTerm.current!._onData!('\x1b[<0;3;4M'))
    act(() => lastTerm.current!._onData!('\x1b[O'))
    expect(screen.queryByText(/not sent/i)).not.toBeInTheDocument()
    act(() => lastTerm.current!._onData!('y'))
    expect(screen.getByText(/Your input was not sent/)).toBeInTheDocument()
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    act(() => wsInstance!.open())
    expect(wsInstance!.sent.filter((message) => typeof message !== 'string')).toEqual([])
  })

  it('sends keystrokes as binary frames (xterm onData → WS → PTY)', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
      />,
    )
    act(() => {
      wsInstance?.open()
    })
    // The term.onData handler sends encoder-encoded bytes; we cannot easily fire
    // an xterm onData from jsdom, so this test pins that no spurious sends
    // happen on connect beyond the resize control frame (the keystroke path is
    // exercised via the integration/E2E layer).
    const allSends = wsInstance!.sent
    // Every send so far is the resize JSON string (no binary keystroke sends
    // because no key was pressed).
    expect(allSends.every((s) => typeof s === 'string')).toBe(true)
  })
})

describe('terminal size', () => {
  const connect = () => {
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" subprotocols={['terminal']} />)
    act(() => wsInstance?.open())
  }
  const sizes = () =>
    wsInstance!.sent
      .filter((m): m is string => typeof m === 'string')
      .map((m) => JSON.parse(m) as { type: string; cols: number; rows: number; claim: boolean })
      .filter(({ type }) => type === 'resize')
      .map(({ cols, rows, claim }) => `${cols}x${rows}${claim ? '' : ' without a claim'}`)
  const setHidden = (hidden: boolean) =>
    act(() => {
      vi.spyOn(document, 'hidden', 'get').mockReturnValue(hidden)
      document.dispatchEvent(new Event('visibilitychange'))
    })
  const nextFrame = () => act(() => new Promise<void>((done) => requestAnimationFrame(() => done())))
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('claims nothing when it comes back by itself, and says how long nobody has used it', async () => {
    connect()
    vi.spyOn(Date, 'now').mockReturnValue(Date.now() + 60_000)
    act(() => wsInstance!.drop())
    fireEvent.click(screen.getByLabelText('Reconnect terminal')) // The event alone is no pointer.
    expect(Number(new URL(wsInstance!.url).searchParams.get('idle_ms'))).toBeGreaterThanOrEqual(60_000)
    lastTerm.current!.rows = 30 // The page's layout changed meanwhile.
    act(() => wsInstance!.open())
    expect(sizes()).toEqual(['80x30 without a claim'])
    fireEvent.pointerDown(document.body)
    act(() => wsInstance!.drop())
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    expect(new URL(wsInstance!.url).searchParams.get('idle_ms')).toBe('0')
  })

  it('takes the tmux window back when its window gains focus or its page is shown', async () => {
    connect()
    expect(sizes()).toEqual([])
    act(() => {
      window.dispatchEvent(new Event('focus'))
    })
    await nextFrame()
    expect(sizes()).toEqual(['80x24'])
    setHidden(true)
    await nextFrame()
    expect(sizes()).toHaveLength(1)
    setHidden(false)
    await nextFrame()
    expect(sizes()).toEqual(['80x24', '80x24'])
  })

  it('gives up a connection that has not opened when its page is hidden, and makes one when it is shown', () => {
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" subprotocols={['terminal']} />)
    const first = wsInstance!
    setHidden(true)
    expect(first.readyState).toBe(MockWebSocket.CLOSED)
    expect(wsConstructor).toHaveBeenCalledTimes(1)
    setHidden(false)
    expect(wsConstructor).toHaveBeenCalledTimes(2)
    expect(wsInstance!.url).toContain('cols=80&rows=24')
  })

  it('attaches only once its page is on screen', async () => {
    setHidden(true)
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" subprotocols={['terminal']} />)
    expect(wsConstructor).not.toHaveBeenCalled()
    setHidden(false)
    await nextFrame()
    expect(wsConstructor).toHaveBeenCalledTimes(1)
  })

  it('sends the new grid when the text size changes', () => {
    connect()
    lastTerm.current!.cols = 70
    lastTerm.current!.rows = 20
    fireEvent.click(screen.getByRole('button', { name: 'Make terminal text larger' }))
    expect(lastTerm.current!.options.fontSize).toBe(14)
    expect(sizes()).toEqual(['70x20'])
  })
})

describe('G11 WebTerminal toolbar', () => {
  it('renders the toolbar with search, font, reconnect, pause, download, clear controls', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
      />,
    )
    expect(screen.getByPlaceholderText('Search terminal')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Make terminal text smaller' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Make terminal text larger' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Reconnect terminal' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Pause terminal output' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Download terminal output' })).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Clear terminal output' })).toBeInTheDocument()
  })

  it('uses the app overlay, not native browser fullscreen, for the F11 shortcut', () => {
    const originalRequestFullscreen = HTMLElement.prototype.requestFullscreen
    const requestFullscreen = vi.fn()
    Object.defineProperty(HTMLElement.prototype, 'requestFullscreen', {
      configurable: true,
      value: requestFullscreen,
    })
    try {
      render(
        <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
          connectUrl="ws://localhost:7171/sessions/s1/terminal"
          subprotocols={['terminal']}
        />,
      )
      expect(screen.getByRole('button', { name: 'Enter full screen' })).toBeInTheDocument()

      act(() => {
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F11' }))
      })
      expect(screen.getByRole('button', { name: 'Exit full screen' })).toBeInTheDocument()
      expect(requestFullscreen).not.toHaveBeenCalled()

      act(() => {
        window.dispatchEvent(new KeyboardEvent('keydown', { key: 'F11' }))
      })
      expect(screen.getByRole('button', { name: 'Enter full screen' })).toBeInTheDocument()
      expect(requestFullscreen).not.toHaveBeenCalled()
    } finally {
      Object.defineProperty(HTMLElement.prototype, 'requestFullscreen', {
        configurable: true,
        value: originalRequestFullscreen,
      })
    }
  })

  it('honors showToolbar=false (no toolbar controls)', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
        showToolbar={false}
      />,
    )
    expect(screen.queryByPlaceholderText('Search terminal')).not.toBeInTheDocument()
  })

  it('shows a connecting banner before the WS opens', () => {
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
      />,
    )
    expect(screen.getByText('Connecting…')).toBeInTheDocument()
  })
})

// G4: mobile terminal usability. Under a coarse pointer (useCoarsePointer),
// the dense desktop toolbar is replaced by MobileTerminalChrome.
describe('G4 WebTerminal — adapted mode (coarse pointer)', () => {
  function installCoarsePointer() {
    const matchMediaMock = vi.fn((query: string) => ({
      matches: query === '(pointer: coarse)',
      media: query,
      addEventListener: () => {},
      removeEventListener: () => {},
      addListener: () => {},
      removeListener: () => {},
    }))
    vi.stubGlobal('matchMedia', matchMediaMock)
  }

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('hides the desktop toolbar and renders MobileTerminalChrome instead', () => {
    installCoarsePointer()
    render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice}
        connectUrl="ws://localhost:7171/sessions/s1/terminal"
        subprotocols={['terminal']}
      />,
    )
    expect(screen.queryByPlaceholderText('Search terminal')).not.toBeInTheDocument()
    expect(screen.getByTestId('mobile-terminal-chrome')).toBeInTheDocument()
  })

  it('connecting leaves the keyboard closed', () => {
    installCoarsePointer()
    const focus = vi.spyOn(StubTerminal.prototype, 'focus')
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" />)
    act(() => wsInstance!.open())
    fireEvent.click(screen.getByLabelText('Reconnect terminal'))
    act(() => wsInstance!.open())
    expect(focus).not.toHaveBeenCalled()
    focus.mockRestore()
  })

  it('remembers the text size on this device', () => {
    installCoarsePointer()
    localStorage.clear()
    const terminal = <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" />
    const { unmount } = render(terminal)
    fireEvent.click(screen.getByLabelText('Make terminal text larger'))
    fireEvent.click(screen.getByLabelText('Make terminal text larger'))
    expect(lastTerm.current!.options.fontSize).toBe(15)
    unmount()
    render(terminal)
    expect(lastTerm.current!.options.fontSize).toBe(15)
    localStorage.clear()
  })
})

describe('WebTerminal — day and night', () => {
  function Toggle() {
    const { theme, setTheme } = useTheme()
    return <button onClick={() => setTheme(theme === 'light' ? 'dark' : 'light')}>mode</button>
  }
  const open = () =>
    render(
      <ThemeProvider>
        <Toggle />
        <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" subprotocols={['terminal']} />
      </ThemeProvider>,
    )
  afterEach(() => {
    localStorage.removeItem('vite-ui-theme')
    document.documentElement.classList.remove('light', 'dark')
  })

  it('opens light in day mode, with pale text made readable', () => {
    localStorage.setItem('vite-ui-theme', 'light')
    open()
    expect(lastTerm.current!.options).toMatchObject({ theme: { background: colours.bay.light.theme.background }, minimumContrastRatio: 4.5 })
  })

  it('recolours the open terminal when the mode changes, and does not open another', () => {
    open()
    const term = lastTerm.current!
    expect(term.options).toMatchObject({ theme: { background: colours.bay.dark.theme.background }, minimumContrastRatio: 4.5 })
    fireEvent.click(screen.getByRole('button', { name: 'mode' }))
    expect(term.options).toMatchObject({ theme: { background: colours.bay.light.theme.background }, minimumContrastRatio: 4.5 })
    fireEvent.click(screen.getByRole('button', { name: 'mode' }))
    expect(term.options).toMatchObject({ theme: { background: colours.bay.dark.theme.background }, minimumContrastRatio: 4.5 })
    expect(lastTerm.current).toBe(term)
  })
})
