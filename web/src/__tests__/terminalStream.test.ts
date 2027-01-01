import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { getTerminalViews } from '../api/client'
import { createTerminalStream, terminalStreamUrl, type TerminalSnapshot, type TerminalStream } from '../components/advanced/terminalStream'

class FakeSocket {
  static readonly OPEN = 1
  readyState = 0
  binaryType = ''
  sent: unknown[] = []
  onopen: (() => void) | null = null
  onmessage: ((event: { data: unknown }) => void) | null = null
  onclose: ((event: { code: number }) => void) | null = null
  send(message: unknown) {
    this.sent.push(message)
  }
  close() {
    this.readyState = 2
  }
  open() {
    this.readyState = FakeSocket.OPEN
    this.onopen?.()
  }
  drop(code = 1006) {
    this.readyState = 3
    this.onclose?.({ code })
  }
  text(data: object) {
    this.onmessage?.({ data: JSON.stringify(data) })
  }
  binary(data: string) {
    this.onmessage?.({ data: new TextEncoder().encode(data).buffer })
  }
  said() {
    return this.sent.filter((one): one is string => typeof one === 'string').map((one) => JSON.parse(one) as Record<string, unknown>)
  }
}

const decode = (bytes: Uint8Array) => new TextDecoder().decode(bytes)

let sockets: FakeSocket[]
let snapshots: (TerminalSnapshot & { text: string })[]
let output: string[]
let taken: (() => void)[]
let oldViews: number
let stream: TerminalStream

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('WebSocket', FakeSocket)
  sockets = []
  snapshots = []
  output = []
  taken = []
  oldViews = 0
  stream = createTerminalStream({
    openSocket: () => {
      const socket = new FakeSocket()
      sockets.push(socket)
      return socket as unknown as WebSocket
    },
    findRefusal: () => Promise.resolve(null),
    onState: () => {},
    onOpen: () => {},
    onRefused: () => {},
    onInputLost: () => {},
    onSnapshot: (snapshot, done) => {
      snapshots.push({ ...snapshot, text: decode(snapshot.data) })
      taken.push(done)
    },
    onOutput: (bytes, done) => {
      output.push(decode(bytes))
      taken.push(done)
    },
    onOldView: () => {
      oldViews++
    },
  })
  stream.connect()
  sockets[0].open()
})

afterEach(() => {
  stream.dispose()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

/** Waits no longer than the link does before its next connection. */
function redial() {
  for (let ms = 0; sockets.length < 2 && ms < 60_000; ms += 100) vi.advanceTimersByTime(100)
}

describe('terminalStreamUrl', () => {
  it('asks for the own view', () => {
    expect(terminalStreamUrl('ws://host/api/sessions/a/terminal', { cols: 80, rows: 24 }, 'page', 12.6)).toBe(
      'ws://host/api/sessions/a/terminal?view=own&cols=80&rows=24&viewer=page&idle_ms=13',
    )
  })
})

describe('the stream', () => {
  const header = { type: 'snapshot', cols: 100, rows: 30, all_history: false, bytes: 8 }

  it('puts a snapshot together, also with an answer to a ping between, and tells output apart', () => {
    const socket = sockets[0]
    socket.text(header)
    socket.binary('scre')
    socket.text({ type: 'pong' })
    socket.binary('en 1')
    socket.binary('more')
    expect(snapshots).toEqual([expect.objectContaining({ cols: 100, rows: 30, allHistory: false, text: 'screen 1' })])
    expect(output).toEqual(['more'])
  })

  it('acks what the terminal took, once, and nothing of an earlier connection', () => {
    const socket = sockets[0]
    socket.text(header)
    socket.binary('screen 1')
    socket.binary('more')
    expect(socket.said()).toEqual([])
    taken[0]()
    taken[0]()
    expect(socket.said()).toEqual([{ type: 'ack', bytes: 8 }])

    socket.drop()
    redial()
    const next = sockets[1]
    next.open()
    next.text(header)
    taken[1]()
    expect(next.said()).toEqual([])
  })

  it('starts over after a reconnect, also in the middle of a snapshot', () => {
    sockets[0].text(header)
    sockets[0].binary('half')
    sockets[0].drop()
    redial()
    sockets[1].open()
    sockets[1].text(header)
    sockets[1].binary('screen 2')
    expect(snapshots.map((one) => one.text)).toEqual(['screen 2'])
    expect(output).toEqual([])
  })

  it('does not take a snapshot header for the answer to a ping', () => {
    vi.advanceTimersByTime(10_000) // the link asks whether the connection works
    sockets[0].text(header)
    vi.advanceTimersByTime(31_000) // no pong came: the connection is given up
    expect(sockets[0].readyState).toBe(2)
  })

  it('waits longer for an answer while a snapshot is on its way, and only then', () => {
    sockets[0].text(header)
    sockets[0].binary('scre')
    vi.advanceTimersByTime(10_000) // silent: the link asks
    vi.advanceTimersByTime(20_000) // the answer is behind what is still on its way
    expect(sockets[0].readyState).toBe(FakeSocket.OPEN)
    sockets[0].binary('en 1')
    sockets[0].text({ type: 'pong' })
    vi.advanceTimersByTime(10_000)
    vi.advanceTimersByTime(6_000)
    expect(sockets[0].readyState).toBe(2)
  })

  it('sends input, size, paste and what it asks for', () => {
    const socket = sockets[0]
    expect(stream.sendInput(new TextEncoder().encode('x'), true)).toBe(true)
    expect(stream.paste('a\nb')).toBe(true)
    expect(stream.resize(90, 20, true)).toBe(true)
    expect(stream.loadHistory()).toBe(true)
    expect(stream.refresh()).toBe(true)
    expect(socket.sent[0]).toEqual(new TextEncoder().encode('x'))
    expect(socket.said()).toEqual([
      // Asks for an answer that covers the typed input.
      { type: 'ping' },
      { type: 'paste', text: 'a\nb' },
      { type: 'resize', cols: 90, rows: 20, claim: true },
      { type: 'history' },
      { type: 'refresh' },
    ])
    expect(stream.paste('x'.repeat(1 << 20))).toBe(false)
    expect(socket.said()).toHaveLength(5)
  })

  it('tells of a daemon that answers with the old view, and lets go', () => {
    sockets[0].binary('\u001b[H drawn by tmux')
    expect(oldViews).toBe(1)
    expect(output).toEqual([])
    expect(stream.isOpen()).toBe(false)
    vi.advanceTimersByTime(60_000)
    expect(sockets).toHaveLength(1)
  })
})

describe('getTerminalViews', () => {
  const answer = (body: object) => vi.stubGlobal('fetch', vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))))

  it('has the views that are named', async () => {
    answer({ attachable: true, views: ['own', 'tmux'] })
    await expect(getTerminalViews('a')).resolves.toEqual(['own', 'tmux'])
  })

  it('has only the old view where none, or none it knows, is named', async () => {
    answer({ attachable: true })
    await expect(getTerminalViews('a')).resolves.toEqual(['tmux'])
    answer({ attachable: true, views: ['later'] })
    await expect(getTerminalViews('a')).resolves.toEqual(['tmux'])
  })
})
