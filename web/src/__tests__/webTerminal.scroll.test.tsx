import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, act } from '@testing-library/react'

// How WebTerminal wires up scrolling: the gestures reach the terminal of the connection that is
// open, once, also after a reconnect. The distance rule is in terminalScroll.test.ts. xterm's
// open() needs a layout that jsdom lacks, so this stub builds only its screen element.

const { StubTerminal, StubFitAddon, StubSearchAddon, StubWebLinksAddon, writeMock, scrollToBottomMock, scrollLinesMock } = vi.hoisted(() => {
  const scrollLinesMock = vi.fn()
  const writeMock = vi.fn()
  const scrollToBottomMock = vi.fn()
  class StubTerminal {
    cols = 80
    rows = 24
    options = { fontSize: 13 }
    buffer = { active: { type: 'normal', length: 0, getLine: () => null } }
    loadAddon() {}
    open(parent: HTMLElement) {
      const xterm = document.createElement('div')
      xterm.className = 'xterm'
      const screen = document.createElement('div')
      screen.className = 'xterm-screen'
      screen.getBoundingClientRect = () => new DOMRect(0, 0, 800, 480)
      xterm.appendChild(screen)
      parent.appendChild(xterm)
      this.element = xterm
    }
    focus() {}
    dispose() {
      this.element?.remove()
    }
    element?: HTMLElement
    write = writeMock
    writeln() {}
    clear() {}
    scrollToBottom = scrollToBottomMock
    scrollLines = scrollLinesMock
    onCursorMove() {}
    onRender() {}
    onData() {}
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
  return { StubTerminal, StubFitAddon, StubSearchAddon, StubWebLinksAddon, writeMock, scrollToBottomMock, scrollLinesMock }
})

const noText = () => Promise.resolve({ text: '', screen_only: false });
const noPhoto = () => Promise.resolve();
const noNotice = () => {};
const noRefusal = () => Promise.resolve();

vi.mock('@xterm/xterm', () => ({ Terminal: StubTerminal }))
vi.mock('@xterm/addon-fit', () => ({ FitAddon: StubFitAddon }))
vi.mock('@xterm/addon-search', () => ({ SearchAddon: StubSearchAddon }))
vi.mock('@xterm/addon-web-links', () => ({ WebLinksAddon: StubWebLinksAddon }))
vi.mock('@xterm/addon-webgl', () => ({
  WebglAddon: class {
    dispose() {}
  },
}))

import { WebTerminal } from '../components/advanced/WebTerminal'

let wsInstance: MockWebSocket | null = null

class MockWebSocket {
  static readonly CONNECTING = 0
  static readonly OPEN = 1
  static readonly CLOSED = 3
  binaryType = 'blob'
  readyState = MockWebSocket.CONNECTING
  onopen: (() => void) | null = null
  onmessage: ((evt: { data: unknown }) => void) | null = null
  onclose: ((evt: { code: number }) => void) | null = null
  onerror: ((evt: unknown) => void) | null = null
  constructor() {
    wsInstance = this
  }
  open() {
    this.readyState = MockWebSocket.OPEN
    this.onopen?.()
  }
  send() {}
  close() {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.({ code: 1006 })
  }
}

class StubResizeObserver {
  observe() {}
  unobserve() {}
  disconnect() {}
}

beforeEach(() => {
  wsInstance = null
  scrollLinesMock.mockClear()
  // @ts-expect-error — inject the mock the component constructs via `new WebSocket(...)`.
  global.WebSocket = MockWebSocket
  global.ResizeObserver = StubResizeObserver
})

afterEach(() => {
  act(() => {
    wsInstance?.close()
  })
  wsInstance = null
})

/** The xterm host div WebTerminal renders (the element the gesture is attached to). */
function terminalHost(container: HTMLElement): HTMLElement {
  const host = container.querySelector<HTMLElement>('.terminal-shell')
  expect(host, 'WebTerminal must render a .terminal-shell host').not.toBeNull()
  return host!
}

/** Drags a finger from one height to another and lets it rest there. */
async function drag(target: Element, from: number, to: number) {
  for (const [type, y] of [['touchstart', from], ['touchmove', to]] as const) {
    const event = new Event(type, { bubbles: true, cancelable: true })
    Object.defineProperty(event, 'touches', { value: [{ clientX: 100, clientY: y }] })
    target.dispatchEvent(event)
  }
  await new Promise((done) => requestAnimationFrame(done))
}
const screenOf = (container: HTMLElement) => container.querySelector('.xterm-screen')!

describe('WebTerminal scrolling', () => {
  it('a finger scrolls the terminal, once, also after the connection changed', async () => {
    const terminal = (id: string) => <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl={`ws://localhost:7171/sessions/${id}/terminal`} />
    const { container, rerender } = render(terminal('s1'))
    await drag(screenOf(container), 400, 300)
    expect(scrollLinesMock.mock.calls).toEqual([[5]])

    act(() => {
      wsInstance?.open()
    })
    rerender(terminal('s2'))
    scrollLinesMock.mockClear()
    await drag(screenOf(container), 300, 340)
    expect(scrollLinesMock.mock.calls).toEqual([[-2]])
  })

  it('output leaves a scrolled-up viewport alone; sending input returns it to the prompt', () => {
    render(<WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://x/s1/terminal" subprotocols={['terminal']} />)
    act(() => {
      wsInstance?.open()
    })
    writeMock.mockClear()
    scrollToBottomMock.mockClear()

    act(() => {
      wsInstance?.onmessage?.({ data: new TextEncoder().encode('status-line clock').buffer })
    })
    expect(writeMock).toHaveBeenCalledTimes(1)
    expect(scrollToBottomMock).not.toHaveBeenCalled()

    ;(window as unknown as { __sessionbaySendBytes: (bytes: string) => void }).__sessionbaySendBytes('ls\r')
    expect(scrollToBottomMock).toHaveBeenCalledTimes(1)
  })

  it('detaches the gesture on unmount', async () => {
    const { container, unmount } = render(
      <WebTerminal loadText={noText} checkTerminal={noRefusal} onNoTerminal={noNotice} sendPhoto={noPhoto} onLateNotice={noNotice} connectUrl="ws://localhost:7171/sessions/s1/terminal" />,
    )
    const host = terminalHost(container)
    unmount()
    await drag(host, 400, 300)
    expect(scrollLinesMock).not.toHaveBeenCalled()
  })
})
