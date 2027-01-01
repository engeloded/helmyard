import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'

// Mock the virtual:pwa-register module before importing the wrapper. The
// wrapper's job is to forward to registerSW with immediate:true so the SW
// activates the moment the bundle loads, AND to fan the plugin's onNeedRefresh
// callback out to onNeedRefresh() subscribers (see src/lib/useSwUpdatePrompt.ts)
// instead of acting on it itself — the update is surfaced as a user-initiated
// Toast, never applied automatically.
let capturedOnNeedRefresh: (() => void) | undefined
const updateSWMock = vi.fn(() => Promise.resolve())
const registerSWMock = vi.fn((opts: { onNeedRefresh?: () => void } & Record<string, unknown>) => {
  capturedOnNeedRefresh = opts.onNeedRefresh as (() => void) | undefined
  return updateSWMock
})
vi.mock('virtual:pwa-register', () => ({
  registerSW: (...args: unknown[]) => registerSWMock(...(args as [never])),
}))

describe('registerServiceWorker', () => {
  beforeEach(() => {
    registerSWMock.mockClear()
    updateSWMock.mockClear()
    capturedOnNeedRefresh = undefined
    vi.resetModules()
  })

  afterEach(() => vi.unstubAllGlobals())

  it.each([true, false])('reloads after an accepted update with a controller at click = %s', async (controlled) => {
    const workers = Object.assign(new EventTarget(), { controller: controlled ? {} : null })
    const waiting = Object.assign(new EventTarget(), { state: 'installed' })
    const reload = vi.fn()
    vi.stubGlobal('navigator', { serviceWorker: workers })
    vi.stubGlobal('window', { location: { reload } })
    const { registerServiceWorker, onNeedRefresh } = await import('@/pwa/registerSW')
    const listener = vi.fn<(accept: () => void) => void>()
    onNeedRefresh(listener)
    registerServiceWorker()
    const { onRegisteredSW, onNeedReload } = registerSWMock.mock.calls[0][0] as {
      onRegisteredSW: (url: string, registration: unknown) => void
      onNeedReload: () => void
    }
    onRegisteredSW('/sw.js', { waiting })
    capturedOnNeedRefresh!()
    onNeedReload()
    workers.dispatchEvent(new Event('controllerchange'))
    expect(updateSWMock).not.toHaveBeenCalled()
    expect(reload).not.toHaveBeenCalled()

    const [accept] = listener.mock.calls[0]
    accept()
    expect(updateSWMock).toHaveBeenCalledOnce()
    expect(reload).not.toHaveBeenCalled()
    waiting.state = 'activated'
    waiting.dispatchEvent(new Event('statechange'))
    expect(reload).toHaveBeenCalledTimes(controlled ? 0 : 1)
    workers.dispatchEvent(new Event('controllerchange'))
    waiting.dispatchEvent(new Event('statechange'))
    expect(reload).toHaveBeenCalledOnce()
  })

  it('calls registerSW with immediate:true so the SW activates on load', async () => {
    const { registerServiceWorker } = await import('@/pwa/registerSW')
    registerServiceWorker()
    expect(registerSWMock).toHaveBeenCalledTimes(1)
    expect(registerSWMock).toHaveBeenCalledWith(expect.objectContaining({ immediate: true }))
  })

  it('wires an onNeedRefresh callback (registerType:"prompt" is what makes the plugin call it)', async () => {
    const { registerServiceWorker } = await import('@/pwa/registerSW')
    registerServiceWorker()
    expect(registerSWMock).toHaveBeenCalledWith(expect.objectContaining({ onNeedRefresh: expect.any(Function) }))
  })

  it('fans onNeedRefresh out to subscribers with the updateSW handle, never invoking updateSW itself', async () => {
    const { registerServiceWorker, onNeedRefresh } = await import('@/pwa/registerSW')
    const listener = vi.fn()
    onNeedRefresh(listener)
    registerServiceWorker()
    // Simulate the plugin detecting a waiting worker.
    capturedOnNeedRefresh!()
    expect(listener).toHaveBeenCalledTimes(1)
    expect(listener).toHaveBeenCalledWith(expect.any(Function))
    // The registration wrapper must NEVER call updateSW on its own — only a
    // user's Reload click (via the listener) may activate the waiting worker.
    expect(updateSWMock).not.toHaveBeenCalled()
  })

  it('replays a pending onNeedRefresh to a listener that subscribes AFTER it already fired (race safety)', async () => {
    const { registerServiceWorker, onNeedRefresh } = await import('@/pwa/registerSW')
    registerServiceWorker()
    // The plugin fires onNeedRefresh before any React hook has mounted yet
    // (registerServiceWorker runs in main.tsx before ReactDOM.render commits).
    capturedOnNeedRefresh!()
    const lateListener = vi.fn()
    onNeedRefresh(lateListener)
    expect(lateListener).toHaveBeenCalledTimes(1)
    expect(lateListener).toHaveBeenCalledWith(expect.any(Function))
  })

  it('checkForUpdate asks the registered worker, and a daemon that is away does not matter', async () => {
    const { registerServiceWorker, checkForUpdate } = await import('@/pwa/registerSW')
    checkForUpdate()
    registerServiceWorker()
    const update = vi.fn(() => Promise.reject(new TypeError('Failed to fetch')))
    const { onRegisteredSW } = registerSWMock.mock.calls[0][0] as unknown as { onRegisteredSW: (url: string, r: unknown) => void }
    onRegisteredSW('/sw.js', { update })
    checkForUpdate()
    expect(update).toHaveBeenCalledTimes(1)
  })

  it('onNeedRefresh returns an unsubscribe function', async () => {
    const { registerServiceWorker, onNeedRefresh } = await import('@/pwa/registerSW')
    const listener = vi.fn()
    const unsubscribe = onNeedRefresh(listener)
    unsubscribe()
    registerServiceWorker()
    capturedOnNeedRefresh!()
    expect(listener).not.toHaveBeenCalled()
  })

  it('onAlertAsked answers the service worker whether a pane shows a page', async () => {
    const worker = new EventTarget()
    vi.stubGlobal('navigator', { serviceWorker: worker })
    const { onAlertAsked } = await import('@/pwa/registerSW')
    const stop = onAlertAsked((url) => url === '/sessions/a')
    const answer = vi.fn()
    const ask = (data: unknown) => worker.dispatchEvent(Object.assign(new Event('message'), { data, ports: [{ postMessage: answer }] }))
    ask({ type: 'SHOWS', url: '/sessions/a' })
    ask({ type: 'SHOWS', url: '/sessions/b' })
    ask({ type: 'OPEN', url: '/sessions/a' })
    expect(answer.mock.calls).toEqual([[true], [false]])
    stop()
    ask({ type: 'SHOWS', url: '/sessions/a' })
    expect(answer).toHaveBeenCalledTimes(2)
  })
})
