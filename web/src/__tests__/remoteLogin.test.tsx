import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { DeviceLogin } from '../components/remote/DeviceLogin'
import { QrCode } from '../components/remote/QrCode'
import { codeEnds, countdown, groupCode } from '../lib/remote'
import { codeOf, ORIGIN, setUp, statusOf } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ code: vi.fn(), toast: vi.fn() }))
vi.mock('../api/client', () => ({ makeLoginCode: api.code }))

const OTHER = 'https://other.example.com'

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.code.mockImplementation(() => Promise.resolve(codeOf()))
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  localStorage.clear()
  sessionStorage.clear()
})

const button = (name = 'Show a login code') => screen.findByRole('button', { name })
const show = (status = setUp()) => renderInRouter(() => <DeviceLogin status={status} toast={api.toast} />)

describe('words of a code', () => {
  it('groups it, counts it down and trusts no wrong clock', () => {
    expect(groupCode('ABCD2345EFGH')).toBe('ABCD 2345 EFGH')
    expect(countdown(545_000)).toBe('9:05')
    expect(countdown(-1)).toBe('0:00')
    const at = (ms: number) => new Date(ms).toISOString()
    expect(codeEnds(at(60_000), 0)).toBe(60_000)
    expect(codeEnds(at(0), 5_000)).toBe(605_000)
    expect(codeEnds(at(3_600_000), 0)).toBe(600_000)
  })

  it('draws the squares with the light edge of 4 around them', () => {
    const { container } = render(<QrCode squares={['101', '011', '110']} label="QR" />)
    expect(screen.getByRole('img', { name: 'QR' })).toHaveAttribute('viewBox', '0 0 11 11')
    expect(container.querySelector('path')).toHaveAttribute('d', 'M4 4h1v1h-1zM6 4h1v1h-1zM5 5h2v1h-2zM4 6h2v1h-2z')
  })
})

describe('DeviceLogin', () => {
  it('says what to do without an https address', async () => {
    show(statusOf())
    expect(await screen.findByText(/A QR code needs an https address/)).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('makes no code before the button, and then shows all of it', async () => {
    show()
    const make = await button()
    expect(api.code).not.toHaveBeenCalled()
    fireEvent.click(make)
    expect(await screen.findByRole('img', { name: /QR code/ })).toBeInTheDocument()
    expect(api.code).toHaveBeenCalledWith(ORIGIN)
    expect(screen.getByText('ABCD 2345 EFGH')).toBeInTheDocument()
    expect(screen.getByText(`${ORIGIN}/login#code=ABCD2345EFGH`)).toBeInTheDocument()
    expect(screen.getByText(/Scan it with the phone/)).toHaveTextContent('a code of its own')
    expect(screen.getByRole('group', { name: 'Login code for a device' })).toHaveFocus()
    expect(JSON.stringify([localStorage, sessionStorage, window.location.href])).not.toContain('ABCD')
  })

  it('copies the code', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText }, configurable: true })
    show()
    fireEvent.click(await button())
    fireEvent.click(await button('Copy the code'))
    await vi.waitFor(() => expect(api.toast).toHaveBeenCalledWith({ title: 'Copied to clipboard' }))
    expect(writeText).toHaveBeenCalledWith('ABCD2345EFGH')
  })

  it('forgets the code when it ends, and makes a new one on request', async () => {
    show()
    const make = await button()
    vi.useFakeTimers({ now: Date.now() })
    await act(async () => void fireEvent.click(make))
    expect(screen.getByText('10:00')).toBeInTheDocument()
    act(() => void vi.advanceTimersByTime(61_000))
    expect(screen.getByText('8:59')).toBeInTheDocument()
    act(() => void vi.advanceTimersByTime(600_000))
    expect(screen.getByRole('status')).toHaveTextContent('expired')
    expect(document.body.textContent).not.toContain('ABCD')
    expect(screen.queryByRole('img')).toBeNull()
    await act(async () => void fireEvent.click(screen.getByRole('button', { name: 'Show a new code' })))
    expect(screen.getByText('ABCD 2345 EFGH')).toBeInTheDocument()
  })

  it.each([
    ['in the card', true],
    ['elsewhere', false],
  ])('gives the new button the focus of an expired code only if it was %s', async (_, inside) => {
    show()
    const make = await button()
    vi.useFakeTimers({ now: Date.now() })
    await act(async () => void fireEvent.click(make))
    act(() => (inside ? screen.getByRole('button', { name: 'Copy the code' }).focus() : (document.activeElement as HTMLElement).blur()))
    act(() => void vi.advanceTimersByTime(601_000))
    const again = screen.getByRole('button', { name: 'Show a new code' })
    expect(document.activeElement).toBe(inside ? again : document.body)
  })

  it('drops the code when the daemon has restarted, which forgot it', async () => {
    function Restarts() {
      const [status, setStatus] = useState(setUp())
      return (
        <>
          <button onClick={() => setStatus(setUp({ started_at: 't2' }))}>restart</button>
          <DeviceLogin status={status} toast={api.toast} />
        </>
      )
    }
    renderInRouter(Restarts)
    fireEvent.click(await button())
    await screen.findByText('ABCD 2345 EFGH')
    fireEvent.click(screen.getByRole('button', { name: 'restart' }))
    expect(screen.queryByText('ABCD 2345 EFGH')).toBeNull()
    expect(screen.getByRole('button', { name: 'Show a login code' })).toBeInTheDocument()
  })

  it('forgets the code when the panel closes', async () => {
    const { unmount } = show()
    fireEvent.click(await button())
    await screen.findByText('ABCD 2345 EFGH')
    unmount()
    show()
    await button()
    expect(screen.queryByText('ABCD 2345 EFGH')).toBeNull()
    expect(api.code).toHaveBeenCalledTimes(1)
  })

  it('lets the user choose between several, and drops the code of the other one', async () => {
    show(setUp({ origins: [OTHER, ORIGIN] }))
    expect(await screen.findByRole('radio', { name: ORIGIN })).toBeChecked()
    fireEvent.click(await button())
    await screen.findByText('ABCD 2345 EFGH')
    fireEvent.click(screen.getByRole('radio', { name: OTHER }))
    expect(screen.queryByText('ABCD 2345 EFGH')).toBeNull()
    fireEvent.click(await button())
    await vi.waitFor(() => expect(api.code).toHaveBeenLastCalledWith(OTHER))
  })

  it('says why no code was made', async () => {
    api.code.mockRejectedValue(new Error('SessionBay is not reached at this address over https'))
    show()
    fireEvent.click(await button())
    expect(await screen.findByRole('alert')).toHaveTextContent('not reached at this address')
  })
})
