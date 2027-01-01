import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createReconnectBackoff } from '../components/advanced/reconnectBackoff'
import { createTerminalLink, type TerminalLink, type TerminalLinkState } from '../components/advanced/terminalLink'
import { TERMINAL_ENDED, findRefusal, type TerminalRefusal } from '../components/advanced/terminalRefusal'
import { APIError } from '../api/types'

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
    this.readyState = 2 // A half-open socket tells nothing more.
  }
  open() {
    this.readyState = FakeSocket.OPEN
    this.onopen?.()
  }
  drop(code = 1006) {
    this.readyState = 3
    this.onclose?.({ code })
  }
  pong() {
    this.onmessage?.({ data: '{"type":"pong"}' })
  }
  pings() {
    return this.sent.filter((message) => message === '{"type":"ping"}').length
  }
}

describe('reconnect backoff', () => {
  it('waits longer each time, up to a limit, then gives up; a reset starts over', () => {
    const backoff = createReconnectBackoff()
    const all = (): number[] => {
      const delays: number[] = []
      for (let delay = backoff.next(); delay !== null; delay = backoff.next()) delays.push(delay)
      return delays
    }
    const delays = all()
    expect(delays.slice(0, 7)).toEqual([500, 1000, 2000, 4000, 8000, 15000, 15000])
    expect(Math.max(...delays)).toBe(15000)
    const total = delays.reduce((sum, delay) => sum + delay)
    expect(total).toBeGreaterThan(4 * 60_000)
    expect(total).toBeLessThan(6 * 60_000)
    expect(backoff.next()).toBeNull()
    backoff.reset()
    expect(all()).toEqual(delays)
  })
})

describe('refusals', () => {
  it.each([
    [401, /sign in/, undefined],
    [403, /sign in/, undefined],
    [404, /ended/, true, true],
    [409, /ended/, true, true],
    [429, /Too many viewers/, undefined, true],
  ])('%i is a good reason to stop', async (status, text, noTerminal, mayPass?: boolean) => {
    const refusal = await findRefusal(() => Promise.reject(new APIError('no', status, {})))
    expect(refusal?.text).toMatch(text)
    expect(refusal?.noTerminal).toBe(noTerminal)
    expect(refusal?.mayPass).toBe(mayPass)
  })

  it.each([new APIError('bad gateway', 502, {}), new APIError('broken', 500, {}), new TypeError('Failed to fetch')])(
    '%s is not: the daemon may come back',
    async (error) => expect(await findRefusal(() => Promise.reject(error))).toBeNull(),
  )

  it('there is none when the daemon would accept', async () => {
    expect(await findRefusal(() => Promise.resolve())).toBeNull()
  })
})

describe('terminal link', () => {
  let sockets: FakeSocket[]
  let states: TerminalLinkState[]
  let refusal: TerminalRefusal | null
  let hidden = false
  let link: TerminalLink
  const onOutput = vi.fn()
  const onRefused = vi.fn()
  const onInputLost = vi.fn()
  const askedWhy = vi.fn()

  const last = () => sockets[sockets.length - 1]
  const state = () => states[states.length - 1]
  const pass = (ms: number) => vi.advanceTimersByTimeAsync(ms)
  const setHidden = (value: boolean) => {
    hidden = value
    document.dispatchEvent(new Event('visibilitychange'))
  }

  beforeEach(() => {
    vi.useFakeTimers()
    vi.stubGlobal('WebSocket', FakeSocket)
    vi.spyOn(document, 'hidden', 'get').mockImplementation(() => hidden)
    hidden = false
    sockets = []
    states = []
    refusal = null
    onOutput.mockReset()
    onRefused.mockReset()
    onInputLost.mockReset()
    askedWhy.mockReset()
    link = createTerminalLink({
      openSocket: () => {
        sockets.push(new FakeSocket())
        return last() as unknown as WebSocket
      },
      findRefusal: () => {
        askedWhy()
        return Promise.resolve(refusal)
      },
      onState: (next) => states.push(next),
      onOpen: () => {},
      onOutput,
      onRefused,
      onInputLost,
    })
  })
  afterEach(() => {
    link.dispose()
    vi.useRealTimers()
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('comes back by itself after a drop, without asking why', async () => {
    link.connect()
    expect(state()).toEqual({ phase: 'connecting' })
    last().open()
    expect(state()).toEqual({ phase: 'connected' })
    last().drop()
    expect(state()).toEqual({ phase: 'reconnecting' })
    expect(link.isOpen()).toBe(false)
    await pass(500)
    expect(sockets).toHaveLength(2)
    last().open()
    expect(state()).toEqual({ phase: 'connected' })
    expect(askedWhy).not.toHaveBeenCalled()
  })

  it('says that the tmux ended, and is back once the session was resumed', async () => {
    link.connect()
    last().open()
    refusal = TERMINAL_ENDED
    last().drop(4001)
    const ended = { phase: 'stopped', text: 'The terminal has ended.' }
    expect(state()).toEqual(ended)
    expect(onRefused).toHaveBeenCalledWith(expect.objectContaining({ noTerminal: true }))
    const told = states.length
    await pass(14_999)
    expect(sockets).toHaveLength(1)
    await pass(1)
    expect(sockets).toHaveLength(2)
    last().drop()
    await pass(0)
    // Its words stay on screen meanwhile.
    expect(states.slice(told).every((next) => next.phase === 'stopped')).toBe(true)
    await pass(15_000)
    last().open()
    expect(state()).toEqual({ phase: 'connected' })
  })

  it('tries again at once after "too many viewers" when the page is shown or online, but not while hidden', async () => {
    refusal = { text: 'Too many viewers', mayPass: true }
    link.connect()
    last().drop()
    await pass(0)
    expect(state()).toEqual({ phase: 'stopped', text: 'Too many viewers' })
    window.dispatchEvent(new Event('online'))
    expect(sockets).toHaveLength(2)
    last().drop()
    await pass(0)
    setHidden(true)
    await pass(600_000)
    expect(sockets).toHaveLength(2)
    setHidden(false)
    expect(sockets).toHaveLength(3)
    // Now the daemon is gone, which is another matter.
    refusal = null
    last().drop()
    await pass(0)
    expect(state()).toEqual({ phase: 'connecting' })
  })

  it('asks why a connection was refused, and stops for good if that cannot pass', async () => {
    refusal = { text: 'Not signed in' }
    link.connect()
    last().drop()
    await pass(600_000)
    window.dispatchEvent(new Event('online'))
    expect(state()).toEqual({ phase: 'stopped', text: 'Not signed in' })
    expect(sockets).toHaveLength(1)
  })

  it('goes on while the daemon does not answer, less and less often, and gives up in the end', async () => {
    link.connect()
    for (let guard = 0; state().phase !== 'stopped' && guard < 100; guard += 1) {
      last().drop()
      await pass(15_000)
    }
    expect(state()).toEqual({ phase: 'stopped', text: expect.stringContaining('nothing answers') })
    expect(onRefused).not.toHaveBeenCalled()
    const attempts = sockets.length
    expect(attempts).toBe(26)
    await pass(600_000)
    expect(sockets).toHaveLength(attempts)
    // There is a network again: that is worth another try.
    window.dispatchEvent(new Event('online'))
    expect(sockets).toHaveLength(attempts + 1)
  })

  it('waits longer after connections that end at once, but not after one that lasted', async () => {
    link.connect()
    last().open()
    last().drop()
    await pass(500)
    last().open()
    last().drop()
    await pass(999)
    expect(sockets).toHaveLength(2)
    await pass(1)
    expect(sockets).toHaveLength(3)
    last().open()
    await pass(10_000)
    last().drop()
    await pass(500)
    expect(sockets).toHaveLength(4)
  })

  it('gives up a socket that does not open', async () => {
    link.connect()
    await pass(10_000)
    expect(askedWhy).toHaveBeenCalledTimes(1)
    await pass(500)
    expect(sockets).toHaveLength(2)
  })

  it('does not try while the page is hidden, and tries at once when it is shown', async () => {
    link.connect()
    last().open()
    setHidden(true)
    last().drop()
    await pass(600_000)
    expect(sockets).toHaveLength(1)
    setHidden(false)
    expect(sockets).toHaveLength(2)
    // Nor does it go on with an attempt, or with an answer to an earlier one.
    last().drop()
    setHidden(true)
    await pass(600_000)
    expect(sockets).toHaveLength(2)
    setHidden(false)
    expect(sockets).toHaveLength(3)
  })

  it('notices a silent connection', async () => {
    link.connect()
    last().open()
    await pass(10_000)
    expect(last().pings()).toBe(1)
    last().pong()
    await pass(10_000)
    expect(last().pings()).toBe(2)
    await pass(4_999)
    expect(state()).toEqual({ phase: 'connected' })
    await pass(1)
    expect(state()).toEqual({ phase: 'reconnecting' })
    await pass(500)
    expect(sockets).toHaveLength(2)
  })

  it('takes output as a sign of life, also while an answer is due', async () => {
    link.connect()
    last().open()
    await pass(10_000)
    for (let n = 0; n < 5; n += 1) {
      await pass(4_000)
      last().onmessage?.({ data: new ArrayBuffer(3) })
    }
    expect(onOutput).toHaveBeenCalledTimes(5)
    expect(state()).toEqual({ phase: 'connected' })
  })

  it('asks a connection at once when the page is shown or the network is back, and never while hidden', async () => {
    link.connect()
    last().open()
    setHidden(true)
    await pass(600_000)
    expect(last().pings()).toBe(0)
    expect(sockets).toHaveLength(1)
    setHidden(false)
    expect(last().pings()).toBe(1)
    last().pong()
    window.dispatchEvent(new Event('online'))
    expect(last().pings()).toBe(2)
    await pass(5_500)
    expect(sockets).toHaveLength(2)
  })

  it('confirms a line once the ping behind it is answered', async () => {
    const delivery = { onArrived: vi.fn(), onLost: vi.fn() }
    link.connect()
    expect(link.sendConfirmed(new Uint8Array([1]), delivery)).toBe(false)
    last().open()
    expect(link.sendConfirmed(new Uint8Array([1]), delivery)).toBe(true)
    expect(last().sent).toEqual([new Uint8Array([1]), '{"type":"ping"}'])
    expect(delivery.onArrived).not.toHaveBeenCalled()
    last().pong()
    last().drop()
    expect(delivery.onArrived).toHaveBeenCalledTimes(1)
    expect(delivery.onLost).not.toHaveBeenCalled()
  })

  it.each([
    ['the socket closes', () => last().drop()],
    ['no answer comes', () => pass(5_000)],
    ['the user reconnects', () => link.reconnect()],
    ['the terminal is left and no answer comes', () => (link.dispose(), pass(5_000))],
    ['the terminal is left and the socket closes', () => (link.dispose(), last().drop())],
  ])('tells that a line may be lost when %s', async (_name, end) => {
    const delivery = { onArrived: vi.fn(), onLost: vi.fn() }
    link.connect()
    last().open()
    link.sendConfirmed(new Uint8Array([1]), delivery)
    await end()
    expect(delivery.onLost).toHaveBeenCalledTimes(1)
    expect(delivery.onArrived).not.toHaveBeenCalled()
    expect(onInputLost).not.toHaveBeenCalled()
  })

  it('tells of several lost lines the last one first', () => {
    const lost: string[] = []
    link.connect()
    last().open()
    for (const line of ['a', 'b', 'c']) link.sendConfirmed(new Uint8Array([1]), { onArrived: vi.fn(), onLost: () => lost.push(line) })
    last().drop()
    expect(lost).toEqual(['c', 'b', 'a'])
  })

  it('waits for the answer to a line after the terminal was left, and only for that', () => {
    const delivery = { onArrived: vi.fn(), onLost: vi.fn() }
    link.connect()
    last().open()
    link.sendConfirmed(new Uint8Array([1]), delivery)
    link.dispose()
    last().onmessage?.({ data: new ArrayBuffer(3) })
    expect(onOutput).not.toHaveBeenCalled()
    expect(last().readyState).toBe(FakeSocket.OPEN)
    last().pong()
    expect(delivery.onArrived).toHaveBeenCalledTimes(1)
    expect(delivery.onLost).not.toHaveBeenCalled()
    expect(last().readyState).not.toBe(FakeSocket.OPEN)
  })

  it('tells of typed input that no answer to a ping has covered', () => {
    link.connect()
    last().open()
    link.sendInput(new Uint8Array([1]), true)
    last().pong()
    link.sendInput(new Uint8Array([2]), false)
    last().drop()
    expect(onInputLost).not.toHaveBeenCalled()
    link.reconnect()
    last().open()
    link.sendInput(new Uint8Array([1]), true)
    link.sendInput(new Uint8Array([2]), true)
    // Output tells nothing of it, and the answer covers only the first.
    last().onmessage?.({ data: new ArrayBuffer(1) })
    last().pong()
    last().drop()
    expect(onInputLost).toHaveBeenCalledTimes(1)
  })

  it('tells of typed input also when the user reconnects before the socket has failed', () => {
    link.connect()
    last().open()
    link.sendControl({ type: 'paste' }, true)
    link.reconnect()
    expect(onInputLost).toHaveBeenCalledTimes(1)
    last().open()
    link.sendInput(new Uint8Array([1]), true)
    last().pong()
    last().drop()
    expect(onInputLost).toHaveBeenCalledTimes(1)
  })

  it('does not take a large paste on a slow network for a dead connection', async () => {
    link.connect()
    last().open()
    const paste = Uint8Array.from({ length: 100_000 }, (_, n) => n % 251)
    link.sendInput(paste, true)
    const parts = last().sent.filter((message) => message instanceof Uint8Array)
    expect(Uint8Array.from(parts.flatMap((part) => [...part]))).toEqual(paste)
    // The network takes one part every four seconds.
    for (let arrived = 0; arrived < parts.length; arrived += 1) {
      await pass(4_000)
      last().pong()
    }
    expect(state()).toEqual({ phase: 'connected' })
    expect(sockets).toHaveLength(1)
    // It stops half-way through another one.
    link.sendInput(paste, true)
    await pass(4_000)
    last().pong()
    await pass(5_000)
    expect(state()).toEqual({ phase: 'reconnecting' })
  })

  it('sends nothing without a connection, and nothing of it later', async () => {
    link.connect()
    expect(link.sendControl({ early: true })).toBe(false)
    last().open()
    last().drop()
    expect(link.sendInput(new Uint8Array([1]), true)).toBe(false)
    await pass(500)
    last().open()
    expect(last().sent).toEqual([])
  })

  it('does not connect before it was asked to, and is silent once disposed', async () => {
    link.reconnect()
    window.dispatchEvent(new Event('online'))
    expect(sockets).toHaveLength(0)
    link.connect()
    last().open()
    const heard = states.length
    link.dispose()
    last().drop()
    await pass(600_000)
    expect(sockets).toHaveLength(1)
    expect(states).toHaveLength(heard)
  })
})
