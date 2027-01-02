import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { ScanCode } from '../components/login/ScanCode'
import { codeOfLoginLink } from '../lib/loginLink'

const decodeMock = vi.fn()
vi.mock('qr/decode.js', () => ({ default: () => decodeMock() }))

const here = window.location.origin
const stop = vi.fn()
const getUserMedia = vi.fn()

beforeEach(() => {
  decodeMock.mockReset().mockImplementation(() => {
    throw new Error('no code')
  })
  stop.mockReset()
  getUserMedia.mockReset().mockResolvedValue({ getTracks: () => [{ stop }] })
  Object.defineProperty(navigator, 'mediaDevices', { value: { getUserMedia }, configurable: true })
  vi.spyOn(HTMLMediaElement.prototype, 'play').mockResolvedValue()
  vi.spyOn(HTMLVideoElement.prototype, 'videoWidth', 'get').mockReturnValue(1280)
  vi.spyOn(HTMLVideoElement.prototype, 'videoHeight', 'get').mockReturnValue(720)
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({ drawImage: vi.fn(), getImageData: vi.fn() } as never)
})
afterEach(() => {
  vi.restoreAllMocks()
  Reflect.deleteProperty(navigator, 'mediaDevices')
})

const open = () => {
  const onCode = vi.fn()
  const onFilled = vi.fn()
  const view = render(<ScanCode onCode={onCode} onFilled={onFilled} />)
  fireEvent.click(screen.getByRole('button', { name: 'Scan QR code' }))
  return { onCode, onFilled, view }
}

describe('ScanCode', () => {
  it('hands over the code of a login link, closes and turns the camera off', async () => {
    decodeMock.mockReturnValue(`${here}/login#code=ABCD1234`)
    const { onCode, onFilled } = open()
    await waitFor(() => expect(onCode).toHaveBeenCalledWith('ABCD1234'))
    await waitFor(() => expect(onFilled).toHaveBeenCalled())
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(stop).toHaveBeenCalled()
    expect(getUserMedia).toHaveBeenCalledWith({ video: { facingMode: 'environment' } })
  })

  it('takes no code of another address, and keeps looking', async () => {
    decodeMock.mockReturnValueOnce('https://evil.example/login#code=ABCD1234').mockReturnValue(`${here}/login#code=GOOD`)
    const { onCode } = open()
    expect(await screen.findByRole('alert')).toHaveTextContent('no login code for')
    await waitFor(() => expect(onCode).toHaveBeenCalledWith('GOOD'))
    expect(onCode).toHaveBeenCalledTimes(1)
  })

  it('says how to go on where the camera is refused', async () => {
    getUserMedia.mockRejectedValue(new DOMException('no', 'NotAllowedError'))
    open()
    expect(await screen.findByRole('alert')).toHaveTextContent('type the code')
  })

  it('turns the camera off when it is closed', async () => {
    open()
    await waitFor(() => expect(decodeMock).toHaveBeenCalled())
    fireEvent.click(screen.getByRole('button', { name: 'Close' }))
    await waitFor(() => expect(stop).toHaveBeenCalled())
    await waitFor(() => expect(screen.getByRole('button', { name: 'Scan QR code' })).toHaveFocus())
  })
})

describe('codeOfLoginLink', () => {
  it.each(['hello', 'https://evil.example/login#code=A', 'https://h.example/other#code=A', 'https://h.example/login', 'javascript:alert(1)'])(
    'finds no code in %s',
    (text) => expect(codeOfLoginLink(text, 'https://h.example')).toBe(''),
  )
  it('finds the code of a link of this address', () => expect(codeOfLoginLink('https://h.example/login#code=A1', 'https://h.example')).toBe('A1'))
})
