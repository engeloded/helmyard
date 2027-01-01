import { act, fireEvent, render, screen, within } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { BrowserPage } from '@/routes/pages/BrowserPage'
import { BrowserRuntimeCard } from '@/components/browser/BrowserRuntimeCard'
import type { BrowserRuntime } from '@/api/browser'
import { stubScreen } from './screen'
import { PALETTES, setPalette } from '@/lib/palette'

const shell = vi.hoisted(() => ({ useShell: vi.fn() }))
vi.mock('@/routes/shellContext', () => shell)
vi.mock('@/routes/BackButton', () => ({ BackButton: () => null }))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children: ReactNode }) => <a href={to}>{children}</a>,
}))

class Stream {
  static OPEN = 1
  static latest: Stream
  readonly readyState = Stream.OPEN
  readonly close = vi.fn()
  readonly send = vi.fn<(message: string) => void>()
  onmessage: ((event: { data: string | Blob }) => void) | null = null
  onclose: (() => void) | null = null

  constructor(readonly url: string) {
    Stream.latest = this
  }

  // A daemon reply, delivered as a websocket text message.
  tell(message: object) {
    act(() => this.onmessage?.({ data: JSON.stringify(message) }))
  }

  state(state = {}) {
    this.tell({ kind: 'state', control: true, view: 'view-1', ...state })
  }

  frame(data: Blob) {
    act(() => this.onmessage?.({ data }))
  }

  commands() {
    return this.send.mock.calls.map(([message]: [string]) => JSON.parse(message))
  }
}

const install = vi.fn()
const remove = vi.fn()
function runtime(status: Partial<BrowserRuntime> = {}, canBrowse = true) {
  shell.useShell.mockReturnValue({
    browser: {
      canBrowse, install, remove, failure: '', pending: false,
      runtime: { supported: true, installed: true, usable: true, version: '1.0', offered: '2.0', ...status },
    },
  })
}

beforeEach(() => {
  stubScreen(1440)
  vi.stubGlobal('WebSocket', Stream)
  vi.stubGlobal('ResizeObserver', class {
    observe() {}
    disconnect() {}
  })
  install.mockReset()
  remove.mockReset()
  runtime()
})
afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
})

function stubSafariImages() {
  vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/605.1.15 Version/27.2 Safari/605.1.15')
  let urls = 0
  const createURL = vi.fn((_data: Blob) => `blob:browser-frame-${++urls}`)
  const revokeURL = vi.fn()
  vi.stubGlobal('URL', class extends URL {
    static createObjectURL = createURL
    static revokeObjectURL = revokeURL
  })
  const loads: { image: HTMLImageElement; decoded: () => void; failed: () => void }[] = []
  vi.stubGlobal('Image', function () {
    const image = document.createElement('img')
    image.decode = () => new Promise<void>((resolve, reject) => {
      loads.push({
        image,
        decoded: () => {
          Object.defineProperties(image, { naturalWidth: { value: 1200 }, naturalHeight: { value: 590 } })
          resolve()
        },
        failed: () => reject(new DOMException('Invalid JPEG', 'EncodingError')),
      })
    })
    return image
  })
  return { loads, createURL, revokeURL }
}

describe('Browser viewer', () => {
  it('keeps wheel coordinates valid while decoding the latest frame and discards obsolete targets', async () => {
    vi.spyOn(navigator, 'userAgent', 'get').mockReturnValue('Mozilla/5.0 (Macintosh) AppleWebKit/537.36 Chrome/159.0 Safari/537.36')
    const decoders: ((image: ImageBitmap) => void)[] = []
    const decode = vi.fn((_blob: Blob) => new Promise<ImageBitmap>((resolve) => decoders.push(resolve)))
    vi.stubGlobal('createImageBitmap', decode)
    const drawImage = vi.fn()
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage } as unknown as CanvasRenderingContext2D)
    const { container } = render(<BrowserPage />)
    const stream = Stream.latest
    stream.state({ target: 1 })
    const canvas = container.querySelector('canvas')!
    const first = new Blob(['first'])
    const latest = new Blob(['latest'])
    stream.frame(first)
    stream.frame(new Blob(['superseded']))
    stream.frame(latest)
    expect(decode.mock.calls).toEqual([[first]])
    const displayed = { width: 1200, height: 590, close: vi.fn() }
    await act(async () => decoders[0](displayed))
    expect(drawImage).toHaveBeenCalledWith(displayed, 0, 0)
    expect(displayed.close).toHaveBeenCalledOnce()
    expect(decode.mock.calls).toEqual([[first], [latest]])

    vi.spyOn(canvas, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 600, 295))
    fireEvent.wheel(canvas, { clientX: 300, clientY: 100, deltaY: 24 })
    expect(stream.commands().at(-1)).toMatchObject({ type: 'mouseWheel', x: 600, y: 200, deltaY: 24 })

    stream.state({ target: 2 })
    const stale = { width: 1200, height: 590, close: vi.fn() }
    await act(async () => decoders[1](stale))
    expect(stale.close).toHaveBeenCalledOnce()
    expect(drawImage).toHaveBeenCalledOnce()
    expect(canvas.width).toBe(0)
  })

  it('keeps the loaded native Safari frame and its wheel geometry while decoding the latest JPEG', async () => {
    const { loads, createURL, revokeURL } = stubSafariImages()
    const { container } = render(<BrowserPage />)
    const stream = Stream.latest
    const displayed = () => container.querySelector('img[data-browser-frame]')
    stream.state({ target: 1 })
    stream.frame(new Blob(['first']))
    expect(container.querySelector('canvas')).toBeNull()
    expect(displayed()).toBeNull()
    expect(createURL.mock.calls[0][0].type).toBe('image/jpeg')
    await act(async () => loads[0].decoded())
    const original = loads[0].image
    expect(displayed()).toBe(original)
    expect(original).toHaveAttribute('alt', '')
    expect(original.draggable).toBe(false)

    stream.frame(new Blob(['invalid']))
    stream.frame(new Blob(['superseded']))
    const latest = new Blob(['latest'], { type: 'image/jpeg' })
    stream.frame(latest)
    expect(loads).toHaveLength(2)
    expect(displayed()).toBe(original)
    vi.spyOn(original, 'getBoundingClientRect').mockReturnValue(new DOMRect(10, 20, 600, 295))
    fireEvent.wheel(original, { clientX: 310, clientY: 120, deltaY: 24 })
    expect(stream.commands().at(-1)).toMatchObject({ type: 'mouseWheel', x: 600, y: 200, deltaY: 24 })

    await act(async () => loads[1].failed())
    expect(displayed()).toBe(original)
    expect(revokeURL.mock.calls).toEqual([['blob:browser-frame-2']])
    expect(createURL.mock.calls[2][0]).toBe(latest)
    await act(async () => loads[2].decoded())
    expect(displayed()).toBe(loads[2].image)
    expect(revokeURL.mock.calls).toEqual([['blob:browser-frame-2'], ['blob:browser-frame-1']])
  })

  it('revokes and clears Safari frames when the target or connection changes', async () => {
    const { loads, revokeURL } = stubSafariImages()
    const { container } = render(<BrowserPage />)
    const stream = Stream.latest
    stream.state({ target: 1 })
    stream.frame(new Blob(['first']))
    await act(async () => loads[0].decoded())
    stream.frame(new Blob(['old target']))
    stream.state({ target: 2 })
    expect(container.querySelector('img[data-browser-frame]')).toBeNull()
    expect(revokeURL).toHaveBeenCalledWith('blob:browser-frame-1')
    expect(revokeURL).toHaveBeenCalledWith('blob:browser-frame-2')
    await act(async () => loads[1].decoded())
    expect(container.querySelector('img[data-browser-frame]')).toBeNull()

    stream.frame(new Blob(['closed connection']))
    act(() => stream.onclose?.())
    await act(async () => loads[2].decoded())
    expect(container.querySelector('img[data-browser-frame]')).toBeNull()
    expect(revokeURL).toHaveBeenCalledTimes(3)
    fireEvent.click(screen.getByRole('button', { name: 'Reconnect' }))
    Stream.latest.state({ target: 1 })
    Stream.latest.frame(new Blob(['new connection']))
    await act(async () => loads[3].decoded())
    expect(container.querySelector('img[data-browser-frame]')).toBe(loads[3].image)
  })

  it('uses the pane location, gates commands by ownership, and removes DevTools on ownership loss', () => {
    const { unmount } = render(<BrowserPage />)
    const stream = Stream.latest
    expect(stream.url).toMatch(/^ws:\/\/.*\/api\/browser\/stream\?pane=[\w-]{32}$/)
    const input = screen.getByRole('textbox', { name: 'URL' })
    stream.state({ control: false, url: 'https://example.test/', back: true })
    expect(input).toHaveValue('https://example.test/')
    expect(input).toHaveAttribute('readonly')
    expect(screen.getByRole('button', { name: 'Page back' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Take control' }))
    stream.state({ url: 'https://example.test/', back: true, secondary: true })
    fireEvent.click(screen.getByRole('button', { name: 'Page back' }))
    fireEvent.click(screen.getByRole('button', { name: 'Reload' }))
    fireEvent.click(screen.getByRole('button', { name: 'Return to main page' }))
    const tools = screen.getByRole('button', { name: 'DevTools' })
    fireEvent.click(tools)
    const inspector = new URL((screen.getByTitle('Chromium DevTools') as HTMLIFrameElement).src)
    expect(inspector.pathname).toBe('/api/browser/devtools/front_end/devtools_app.html')
    expect(inspector.searchParams.get('ws')).toBe(location.host + '/api/browser/inspect?view=view-1')
    stream.state({ control: false })
    expect(screen.queryByTitle('Chromium DevTools')).not.toBeInTheDocument()
    stream.state()
    expect(tools).toHaveAttribute('aria-pressed', 'false')
    expect(stream.commands()).toEqual([{ kind: 'take' }, { kind: 'back' }, { kind: 'reload' }, { kind: 'return' }])
    unmount()
    expect(stream.close).toHaveBeenCalledOnce()
  })

  it('confirms only the exact private navigation that initiated the approval', () => {
    render(<BrowserPage />)
    const stream = Stream.latest
    stream.state()
    const input = screen.getByRole('textbox', { name: 'URL' })
    fireEvent.change(input, { target: { value: 'localhost:5173/path' } })
    fireEvent.submit(input.closest('form')!)
    const approval = { kind: 'approve', origin: 'http://localhost:5173', addresses: ['127.0.0.1'] }
    stream.tell({ ...approval, url: 'http://localhost:5173/earlier' })
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
    stream.tell({ ...approval, url: 'http://localhost:5173/path' })
    expect(screen.getByRole('alertdialog')).toHaveTextContent('127.0.0.1')
    fireEvent.click(screen.getByRole('button', { name: 'Allow and open' }))
    expect(stream.commands()).toEqual([
      { kind: 'navigate', url: 'http://localhost:5173/path' },
      { kind: 'navigate', url: 'http://localhost:5173/path', approve: true },
    ])
    expect(screen.queryByRole('alertdialog')).not.toBeInTheDocument()
  })

  it('offers a new connection after the stream closes', () => {
    const { rerender } = render(<BrowserPage />)
    const original = Stream.latest
    original.state()
    act(() => original.onclose?.())
    runtime({ reason: 'Chromium could not start.' })
    rerender(<BrowserPage />)
    expect(screen.getByRole('status')).toHaveTextContent('Chromium disconnected')
    fireEvent.click(screen.getByRole('button', { name: 'Reconnect' }))
    expect(Stream.latest).not.toBe(original)
    expect(original.close).toHaveBeenCalledOnce()
  })

  it.each(Object.keys(PALETTES))('shows the bay while Chromium is not there, in %s only if that has a scene', (palette) => {
    setPalette(palette)
    runtime({ usable: false, reason: 'Chromium could not start.' }, false)
    const { container } = render(<BrowserPage />)
    expect(screen.getByRole('status')).toHaveTextContent('Chromium could not start')
    expect(!!container.querySelector('[data-bay]')).toBe(palette !== 'paper' && palette !== 'graphite')
    setPalette('bay')
    delete document.documentElement.dataset.palette
  })

  it('keeps a direct mobile URL out of the stream even when Chromium is installed', () => {
    stubScreen(375, true)
    const last = Stream.latest
    render(<BrowserPage />)
    expect(screen.getByRole('status')).toHaveTextContent('Browser is available on desktop')
    expect(screen.getByRole('link', { name: 'Go to Overview' })).toHaveAttribute('href', '/')
    expect(Stream.latest).toBe(last)
  })

  it('forwards keys, composed text and paste from the page input', () => {
    render(<BrowserPage />)
    const stream = Stream.latest
    stream.state()
    const keys = screen.getByRole('textbox', { name: 'Chromium page input' })
    fireEvent.keyDown(keys, { key: 'A', code: 'KeyA', shiftKey: true })
    fireEvent.keyUp(keys, { key: 'A', code: 'KeyA', shiftKey: true })
    fireEvent.keyDown(keys, { key: 'ArrowLeft', code: 'ArrowLeft' })
    fireEvent.compositionEnd(keys, { data: '漢字' })
    fireEvent.paste(keys, { clipboardData: { getData: () => 'example' } })
    expect(stream.commands()).toEqual([
      { kind: 'key', type: 'keyDown', key: 'A', code: 'KeyA', modifiers: 8, text: 'A' },
      { kind: 'key', type: 'keyUp', key: 'A', code: 'KeyA', modifiers: 8 },
      { kind: 'key', type: 'rawKeyDown', key: 'ArrowLeft', code: 'ArrowLeft', modifiers: 0 },
      { kind: 'text', text: '漢字' },
      { kind: 'text', text: 'example' },
    ])
  })
})

describe('Chromium runtime card', () => {
  it('places the heading above the glass settings card', () => {
    runtime({ version: '2.0' })
    render(<BrowserRuntimeCard />)
    const heading = screen.getByRole('heading', { name: 'Chromium for Browser' })
    const card = screen.getByRole('button', { name: 'Remove Chromium' }).closest('.glass')
    expect(card).toBeInTheDocument()
    expect(heading.nextElementSibling).toBe(card)
  })

  it('offers repair after a launch failure even while Browser can reconnect', () => {
    runtime({ version: '2.0', reason: 'Chromium could not start.' })
    render(<BrowserRuntimeCard />)
    expect(screen.getByText('Chromium could not start.')).toBeVisible()
    fireEvent.click(screen.getByRole('button', { name: 'Repair Chromium 2.0' }))
    expect(install).toHaveBeenCalledWith('2.0')
  })

  it('installs the offered version and disables actions while the install runs', () => {
    runtime({ installed: false, usable: false }, false)
    const { rerender } = render(<BrowserRuntimeCard />)
    fireEvent.click(screen.getByRole('button', { name: 'Install Chromium 2.0' }))
    expect(install).toHaveBeenCalledWith('2.0')
    runtime({ installed: false, usable: false, job: { running: true, action: 'install' } }, false)
    rerender(<BrowserRuntimeCard />)
    expect(screen.getByRole('button', { name: 'Install Chromium 2.0' })).toBeDisabled()
    expect(screen.getByRole('status')).toHaveTextContent('Preparing Chromium')
  })

  it('offers an update, reports job errors and confirms removal', () => {
    runtime({ job: { running: false, action: 'install', error: 'Download failed.' } })
    render(<BrowserRuntimeCard />)
    expect(screen.getByRole('alert')).toHaveTextContent('Download failed.')
    fireEvent.click(screen.getByRole('button', { name: 'Update Chromium 2.0' }))
    expect(install).toHaveBeenCalledWith('2.0')
    fireEvent.click(screen.getByRole('button', { name: 'Remove Chromium' }))
    expect(remove).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('alertdialog')).getByRole('button', { name: 'Remove Chromium' }))
    expect(remove).toHaveBeenCalledOnce()
  })
})
