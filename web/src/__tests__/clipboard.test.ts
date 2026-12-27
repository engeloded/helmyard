import { afterEach, describe, expect, it, vi } from 'vitest'
import { pasteContent, readClipboard, writeClipboardLater, writeClipboardText } from '../lib/clipboard'

const setClipboard = (value: unknown) => Object.defineProperty(navigator, 'clipboard', { configurable: true, value })
const setCommand = (command: unknown) => Object.defineProperty(document, 'execCommand', { configurable: true, value: command })
/** A browser that asks the page what to copy. */
const asks = (setData: (type: string, text: string) => void) => document.dispatchEvent(Object.assign(new Event('copy', { cancelable: true }), { clipboardData: { setData } }))

describe('clipboard', () => {
  afterEach(() => {
    setClipboard(undefined)
    setCommand(undefined)
    document.body.replaceChildren()
  })

  it('tells that a copy worked only where it did', async () => {
    setClipboard({ writeText: vi.fn().mockResolvedValue(undefined) })
    expect(await writeClipboardText('a')).toBe(true)
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('denied')) })
    setCommand(() => false)
    expect(await writeClipboardText('a')).toBe(false)
    setCommand(undefined)
    expect(await writeClipboardText('a')).toBe(false)
  })

  it('copies without the asynchronous API, and leaves focus and page as they were', async () => {
    const input = document.body.appendChild(document.createElement('input'))
    input.focus()
    const setData = vi.fn()
    setCommand(() => {
      asks(setData)
      return document.getSelection()?.toString() === 'one\ntwo'
    })
    expect(await writeClipboardText('one\ntwo')).toBe(true)
    expect(setData).toHaveBeenCalledWith('text/plain', 'one\ntwo')
    expect(document.activeElement).toBe(input)
    expect(document.body.childElementCount).toBe(1)
  })

  it('does not believe a browser that says it copied but never asked for the text', async () => {
    setCommand(() => true)
    expect(await writeClipboardText('a')).toBe(false)
  })

  it('hands over a text that is still loading within the tap', async () => {
    vi.stubGlobal('ClipboardItem', class { constructor(readonly parts: Record<string, Promise<Blob>>) {} })
    const write = vi.fn(async ([item]: { parts: Record<string, Promise<Blob>> }[]) => void (await item.parts['text/plain']))
    setClipboard({ write })
    let loaded = (_: string) => {}
    const copied = writeClipboardLater(new Promise((resolve) => (loaded = resolve)))
    expect(write).toHaveBeenCalledOnce()
    loaded('late')
    expect(await copied).toBe(true)
    expect((await write.mock.calls[0][0][0].parts['text/plain']).size).toBe(4)
    expect(await writeClipboardLater(Promise.reject(new Error('gone')))).toBe(false)
    vi.unstubAllGlobals()
    expect(await writeClipboardLater(Promise.resolve('no such thing here'))).toBe(false)
  })

  const item = (parts: Record<string, string>) => ({
    types: Object.keys(parts),
    getType: (type: string) => Promise.resolve(new Blob([parts[type]], { type })),
  })

  it('tells a refused read from an empty clipboard', async () => {
    expect(await readClipboard()).toBeNull()
    setClipboard({ read: vi.fn().mockRejectedValue(new Error('denied')) })
    expect(await readClipboard()).toBeNull()
    setClipboard({ read: vi.fn().mockResolvedValue([]) })
    expect(await readClipboard()).toEqual({ text: '', photos: [] })
  })

  it('reads a screenshot as a photo, but a copied table as its text', async () => {
    setClipboard({ read: vi.fn().mockResolvedValue([item({ 'image/png': 'pixels' })]) })
    const screenshot = await readClipboard()
    expect(screenshot?.text).toBe('')
    expect(screenshot?.photos.map(({ type, size }) => ({ type, size }))).toEqual([{ type: 'image/png', size: 6 }])
    setClipboard({ read: vi.fn().mockResolvedValue([item({ 'text/html': '<b>a</b>', 'image/png': 'pixels', 'text/plain': 'a\tb' })]) })
    expect(await readClipboard()).toEqual({ text: 'a\tb', photos: [] })
  })

  it('takes the same from a paste or a drop, and leaves other files out', () => {
    const photo = new File(['x'], 'x.png', { type: 'image/png' })
    const files = [photo, new File(['x'], 'x.pdf', { type: 'application/pdf' })]
    const data = (text: string) => ({ files, getData: () => text }) as unknown as DataTransfer
    expect(pasteContent(data(''))).toEqual({ text: '', photos: [photo] })
    expect(pasteContent(data('a'))).toEqual({ text: 'a', photos: [] })
  })

  it('takes a file copied on a Mac, which comes with its name as text', () => {
    const photo = new File(['x'], 'Caf\u00e9 1.png', { type: 'image/png' })
    const other = new File(['x'], 'b.png', { type: 'image/png' })
    const data = (text: string, ...files: File[]) => ({ files, getData: () => text }) as unknown as DataTransfer
    expect(pasteContent(data('Cafe\u0301 1.png', photo))).toEqual({ text: '', photos: [photo] })
    expect(pasteContent(data('b.png\rCaf\u00e9 1.png', photo, other))).toEqual({ text: '', photos: [photo, other] })
    expect(pasteContent(data('see b.png', other))).toEqual({ text: 'see b.png', photos: [] })
    expect(pasteContent(data('b.png'))).toEqual({ text: 'b.png', photos: [] })
  })
})
