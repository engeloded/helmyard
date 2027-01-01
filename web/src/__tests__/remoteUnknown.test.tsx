import { act, cleanup, fireEvent, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { awaitRestart } from '../lib/restart'
import { ORIGIN, setUp, statusOf } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

// A change whose answer never came: it may be saved, or the request may never have arrived.

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn(), remove: vi.fn(), toast: vi.fn(), restarted: vi.fn() }))
vi.mock('../api/client', () => ({ getRemote: api.get, setRemote: api.set, removeRemote: api.remove, makeLoginCode: vi.fn() }))

const NEW = 'https://new.example.com'
const lost = () => new TypeError('Failed to fetch')

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(statusOf())
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
/** Shows the page and sends an address, with the clock stopped from then on. */
async function send() {
  renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.restarted} />)
  const field = await screen.findByRole('textbox', { name: 'Your https address' })
  vi.useFakeTimers()
  fireEvent.change(field, { target: { value: NEW } })
  await act(async () => press('Check and save'))
}

describe('waiting for a restart', () => {
  const same = () => Promise.resolve({ started_at: 't1' })
  const answer = async (ask: () => Promise<{ started_at: string }>, stays?: number) => {
    vi.useFakeTimers()
    const out = vi.fn()
    void awaitRestart('t1', ask, () => false, stays).then(out)
    return out
  }

  it('goes on for 90 s, as the daemon may take 70 s to stop', async () => {
    const out = await answer(same)
    await pass(89_000)
    expect(out).not.toHaveBeenCalled()
    await pass(2000)
    expect(out).toHaveBeenCalledWith(null)
  })

  it('knows that the daemon stayed when each answer takes a while', async () => {
    const out = await answer(() => new Promise((done) => setTimeout(() => done({ started_at: 't1' }), 400)), 85_000)
    await pass(89_000)
    expect(out).toHaveBeenCalledWith({ started_at: 't1' })
  })

  it('says so at the end as well, when an answer failed on the way', async () => {
    let asked = 0
    const out = await answer(() => (++asked === 20 ? Promise.reject(lost()) : same()), 85_000)
    await pass(91_000)
    expect(out).toHaveBeenCalledWith({ started_at: 't1' })
  })

  it('gives the answer of a daemon that stayed only after good ones for that long without a break', async () => {
    let asked = 0
    const out = await answer(() => (++asked === 3 ? Promise.reject(lost()) : same()), 4000)
    await pass(6000)
    expect(out).not.toHaveBeenCalled()
    await pass(1000)
    expect(out).toHaveBeenCalledWith({ started_at: 't1' })
  })
})

describe('a change with no answer', () => {
  it('is given up when the connection hangs', async () => {
    api.set.mockImplementation((_, signal: AbortSignal) => new Promise((_done, fail) => signal.addEventListener('abort', () => fail(signal.reason))))
    await send()
    await pass(39_000)
    expect(screen.getByText(/^Checking that/)).toBeTruthy()
    await pass(2000)
    expect(screen.queryByText(/^Checking that/)).toBeNull()
    expect(api.get.mock.calls.length).toBeGreaterThan(1)
  })

  it.each([
    ['a network error', lost()],
    ['an answer of a proxy', new APIError('bad gateway', 502, {})],
  ])('waits after %s without saying that it is saved', async (_, error) => {
    api.set.mockRejectedValue(error)
    await send()
    expect(screen.getByText('No answer came. Waiting for SessionBay…')).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent('SessionBay restarts')
  })

  it('does not say that nothing changed when the old address could not be put back', async () => {
    const says = 'SessionBay could not restart, and could not put back what was set up before'
    api.set.mockRejectedValue(new APIError(says, 500, { reason: 'half_done', error: says }))
    await send()
    expect(screen.getByRole('alert')).toHaveTextContent(says)
    expect(screen.getByRole('alert')).not.toHaveTextContent('Not changed')
    expect(api.get).toHaveBeenCalledTimes(2)
  })

  it('reads the status again when the daemon did not restart, and says to look', async () => {
    api.set.mockRejectedValue(lost())
    await send()
    await pass(9000)
    expect(screen.getByText(/Waiting for SessionBay/)).toBeInTheDocument()
    const reads = api.get.mock.calls.length
    await pass(1000)
    expect(screen.getByRole('alert')).toHaveTextContent('No answer came, so look whether the address below is the one you want.')
    expect(screen.getByRole('alert')).not.toHaveTextContent('Not changed')
    expect(api.get.mock.calls.length).toBeGreaterThan(reads + 1)
    expect(api.restarted).not.toHaveBeenCalled()
  })

  it('claims no new address after a restart', async () => {
    api.set.mockRejectedValue(lost())
    await send()
    api.get.mockResolvedValue(setUp({ started_at: 't2' }))
    await pass(1000)
    expect(api.restarted).toHaveBeenCalled()
    expect(api.toast).toHaveBeenCalledWith({ title: 'SessionBay restarted. Look whether the address is the one you want' })
  })

  it('waits for a saved change however long the old daemon answers', async () => {
    api.set.mockResolvedValue({ restarting: true, started_at: 't1' })
    await send()
    await pass(20_000)
    expect(screen.getByText(/SessionBay restarts. This page goes on by itself/)).toBeInTheDocument()
  })

  it('does not say after a yes to leaving that the address was changed', async () => {
    api.set.mockRejectedValueOnce(new APIError('this page would lose its connection', 409, { reason: 'own_address' })).mockRejectedValue(lost())
    await send()
    await act(async () => press('Go ahead'))
    const said = screen.getByRole('status')
    expect(said).toHaveTextContent('No answer came, so it is not known whether the address was changed.')
    expect(said).not.toHaveTextContent('Saved')
    expect(said).toHaveTextContent('If it was, go on at:')
    expect(within(said).getByRole('link', { name: NEW })).toHaveAttribute('href', `${NEW}/settings/remote`)
    expect(within(said).getByRole('button', { name: 'Load the page again' })).toBeInTheDocument()
    expect(document.body).not.toHaveTextContent(ORIGIN)
  })
})
