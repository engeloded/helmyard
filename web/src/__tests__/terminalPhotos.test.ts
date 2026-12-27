import { afterEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import type { TerminalNotice } from '../components/advanced/terminalCopyPaste'
import { createPhotoQueue, MAX_PHOTO_BYTES } from '../components/advanced/terminalPhotos'

const photo = (name: string, type = 'image/png') => new File([name], name, { type })
const ofSize = (size: number) => Object.defineProperty(photo('big'), 'size', { value: size })

describe('photo queue', () => {
  afterEach(() => vi.unstubAllGlobals())

  function queue() {
    const notices: TerminalNotice[] = []
    const sendPhotos = createPhotoQueue()
    const send = (photos: File[], upload: (photo: Blob) => Promise<void>) => sendPhotos(photos, upload, (notice) => notices.push(notice))
    return { notices, send }
  }

  it('sends one after the other, in order, also what comes meanwhile', async () => {
    const { notices, send } = queue()
    const events: string[] = []
    const upload = async (blob: Blob) => {
      const { name } = blob as File
      events.push(`${name} starts`)
      await Promise.resolve()
      events.push(`${name} ends`)
    }
    const first = send([photo('a'), photo('b')], upload)
    await Promise.all([first, send([photo('c')], upload)])
    expect(events).toEqual(['a', 'b', 'c'].flatMap((name) => [`${name} starts`, `${name} ends`]))
    expect(notices).toEqual([
      { text: 'Uploading 2 photos…', pending: true },
      { text: '2 photos added. They go with your next message.' },
      { text: 'Uploading photo…', pending: true },
      { text: 'Photo added. It goes with your next message.' },
    ])
  })

  it.each([
    ['too large', ofSize(MAX_PHOTO_BYTES + 1), undefined, 'The photo was not added. It is larger than 20 MB.'],
    ['refused', photo('a'), new APIError('The file is not a picture.', 415, {}), 'The photo was not added. The file is not a picture.'],
    ['session gone', photo('a'), new APIError('api: no attachable tmux', 409, {}), 'The photo was not added. The session has no live terminal any more.'],
    ['offline', photo('a'), new TypeError('Failed to fetch'), 'The photo may not have been added. The connection was lost. Check the input box before you try again: the photo may be there.'],
  ])('explains a failure: %s', async (_, file, error, text) => {
    const { notices, send } = queue()
    const upload = vi.fn(() => (error ? Promise.reject(error) : Promise.resolve()))
    await send([file], upload)
    expect(notices.at(-1)).toEqual({ text, failed: true })
    expect(upload).toHaveBeenCalledTimes(error ? 1 : 0)
  })

  it('goes on after a photo that fails, and tells how many did', async () => {
    const { notices, send } = queue()
    const upload = vi.fn().mockResolvedValue(undefined)
    await send([photo('a'), ofSize(MAX_PHOTO_BYTES + 1), photo('c')], upload)
    expect(upload).toHaveBeenCalledTimes(2)
    expect(notices.at(-1)?.text).toBe('1 of 3 photos was not added. It is larger than 20 MB.')
  })

  it('turns a picture agents cannot read into a JPEG, or says that it cannot', async () => {
    const heic = photo('a.heic', 'image/heic')
    const draw = vi.fn()
    vi.stubGlobal('createImageBitmap', vi.fn().mockResolvedValue({ width: 4, height: 3, close: vi.fn() }))
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage: draw } as never)
    vi.spyOn(HTMLCanvasElement.prototype, 'toBlob').mockImplementation((done, type) => done(new Blob(['jpeg'], { type })))
    const { notices, send } = queue()
    const upload = vi.fn().mockResolvedValue(undefined)
    await send([heic], upload)
    expect(draw).toHaveBeenCalled()
    expect(upload.mock.calls[0][0].type).toBe('image/jpeg')

    vi.stubGlobal('createImageBitmap', vi.fn().mockRejectedValue(new DOMException('no decoder')))
    await send([heic], upload)
    expect(upload).toHaveBeenCalledTimes(1)
    expect(notices.at(-1)?.text).toContain('Save it as a JPEG or PNG first')
  })
})
