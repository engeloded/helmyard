import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError } from '../api/types'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { ORIGIN, setUp, statusOf } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn(), remove: vi.fn(), code: vi.fn(), toast: vi.fn(), restarted: vi.fn() }))
vi.mock('../api/client', () => ({ getRemote: api.get, setRemote: api.set, removeRemote: api.remove, makeLoginCode: api.code }))

beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(statusOf())
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
})

async function show(allowed?: string[]) {
  renderInRouter(() => <RemoteSettings allowed={allowed} toast={api.toast} onRestarted={api.restarted} />)
  await screen.findByRole('region', { name: 'Log in a device' })
  return screen.getByRole('region', { name: 'Address' })
}
const field = () => screen.getByRole('textbox', { name: 'Your https address' })
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const enter = (origin: string) => {
  fireEvent.change(field(), { target: { value: origin } })
  press('Check and save')
}
const refused = (reason: string, says: string, status = 409) => new APIError(says, status, { reason, error: says })
const saved = { restarting: false, started_at: 't1' }
const dialog = () => within(screen.getByRole('dialog'))

describe('Address: nothing set up', () => {
  it('says what it is for and what it gives away', async () => {
    const panel = await show()
    expect(panel).toHaveTextContent('your phone or another computer can open SessionBay')
    expect(panel).toHaveTextContent('can run programs on this computer as you')
    expect(panel).toHaveTextContent('you need its permission')
    expect(panel).not.toHaveTextContent('connected server')
    expect(panel).not.toHaveTextContent('Network')
    expect(screen.getByRole('button', { name: 'Check and save' })).toBeDisabled()
  })

  it('says that a login reaches the connected servers too', async () => {
    api.get.mockResolvedValue(statusOf({ connected_servers: 2 }))
    expect(await show()).toHaveTextContent('also reaches your 2 connected servers')
  })

  it('says that a removed address is in force until the restart', async () => {
    api.get.mockResolvedValue(statusOf({ in_force: false }))
    expect(await show()).toHaveTextContent('former address stays in force until SessionBay restarts')
  })

  it('offers only the ways that the daemon lists', async () => {
    api.get.mockResolvedValue(statusOf({ ways: [] }))
    await show()
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('names the addresses that stand under Network', async () => {
    expect(await show(['https://a.example.com', 'http://b.example.com'])).toHaveTextContent('https://a.example.com stands under Network, and works for QR codes as well')
    expect(screen.getByRole('region', { name: 'Address' })).not.toHaveTextContent('b.example.com')
  })

  it('says that the status cannot be read', async () => {
    api.get.mockRejectedValue(new Error('no daemon'))
    renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.restarted} />)
    expect(await screen.findByRole('alert')).toHaveTextContent('no daemon')
  })
})

describe('Address: saving', () => {
  it('shows that the check runs', async () => {
    api.set.mockReturnValue(new Promise(() => {}))
    await show()
    enter(` ${ORIGIN} `)
    expect(await screen.findByText(/takes up to 10 seconds/)).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Check and save' })).toBeDisabled()
    expect(api.set).toHaveBeenCalledWith({ way: 'other', origin: ORIGIN, anyway: false, leave: false }, expect.any(AbortSignal))
  })

  it.each([
    ['bad address', 400, '', 'the address begins with https://'],
    ['something_else', 409, 'something_else', 'something else answers at this address'],
    ['host_changed', 409, 'host_changed', 'the proxy changes the name of the host'],
    ['check_runs', 409, 'check_runs', 'another address is being checked'],
    ['newer_record', 409, 'newer_record', 'made by a newer version'],
    ['broken_record', 409, 'broken_record', 'remove it first'],
    ['invalid_config', 409, 'invalid_config', 'the file is not valid'],
    ['editor_busy', 409, 'editor_busy', 'VS Code is being installed'],
  ])('shows the words of %s and offers no way round them', async (_, status, reason, says) => {
    api.set.mockRejectedValue(refused(reason, says, status))
    await show()
    enter(ORIGIN)
    expect(await screen.findByRole('alert')).toHaveTextContent(says)
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(api.set).toHaveBeenCalledTimes(1)
  })

  it.each(['sign_in', 'unreachable', 'untrusted_certificate'])('sends again after %s only after a yes', async (reason) => {
    api.set.mockRejectedValueOnce(refused(reason, 'it could not be checked')).mockResolvedValue(saved)
    await show()
    enter(ORIGIN)
    expect(await screen.findByRole('dialog')).toHaveTextContent('It could not be checked')
    expect(api.set).toHaveBeenCalledTimes(1)
    fireEvent.click(dialog().getByRole('button', { name: 'Save anyway' }))
    await waitFor(() => expect(api.set).toHaveBeenLastCalledWith({ way: 'other', origin: ORIGIN, anyway: true, leave: false }, expect.any(AbortSignal)))
  })

  it('sends nothing after a no', async () => {
    api.set.mockRejectedValue(refused('unreachable', 'not reached'))
    await show()
    enter(ORIGIN)
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Cancel' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(api.set).toHaveBeenCalledTimes(1)
  })

  it('asks for each yes in turn, and says where to go on when this page loses its address', async () => {
    api.set
      .mockRejectedValueOnce(refused('unreachable', 'not reached'))
      .mockRejectedValueOnce(refused('own_address', 'this page would lose its connection'))
      .mockResolvedValue({ restarting: true, started_at: 't1' })
    await show()
    enter('https://new.example.com')
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: 'Save anyway' }))
    await screen.findByRole('button', { name: 'Go ahead' })
    expect(api.set).toHaveBeenCalledTimes(2)
    press('Go ahead')
    expect(await screen.findByRole('link', { name: 'https://new.example.com' })).toHaveAttribute('href', 'https://new.example.com/settings/remote')
    expect(api.set).toHaveBeenLastCalledWith({ way: 'other', origin: 'https://new.example.com', anyway: true, leave: true }, expect.any(AbortSignal))
    expect(document.querySelector('[data-restarting]')).not.toBeNull()
    expect(api.get).toHaveBeenCalledTimes(1)
  })

  it('says what the user does by hand where SessionBay cannot restart itself', async () => {
    api.get.mockResolvedValue(statusOf({ restart: { available: false, how: 'start it again' } }))
    api.set.mockResolvedValue({ ...saved, how: 'end sessionbay serve and start it again' })
    const panel = await show()
    expect(panel).toHaveTextContent('cannot restart itself here. After saving: start it again')
    api.get.mockResolvedValue(setUp({ in_force: false, origins: [], restart: { available: false, how: 'start it again' } }))
    enter(ORIGIN)
    expect(await screen.findByText(/To put it in force: end sessionbay serve/)).toBeInTheDocument()
    expect(await screen.findByText(/not in force yet: SessionBay has to restart. Start it again/)).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Log in a device' })).toHaveTextContent('once SessionBay has restarted')
  })

  it('waits for the restart, then reads again', async () => {
    api.set.mockResolvedValue({ restarting: true, started_at: 't1' })
    await show()
    enter(ORIGIN)
    expect(await screen.findByText(/SessionBay restarts. This page goes on by itself/)).toBeInTheDocument()
    api.get.mockRejectedValueOnce(new TypeError('Failed to fetch')).mockResolvedValue(setUp({ started_at: 't2' }))
    await waitFor(() => expect(api.restarted).toHaveBeenCalled(), { timeout: 5000 })
    expect(await screen.findByRole('button', { name: 'Change' })).toBeInTheDocument()
    expect(document.querySelector('[data-restarting]')).toBeNull()
  }, 10_000)
})

describe('Address: set up', () => {
  it('keeps the focus on what follows Change and Cancel', async () => {
    api.get.mockResolvedValue(setUp())
    await show()
    press('Change')
    expect(field()).toHaveFocus()
    press('Cancel')
    expect(screen.getByRole('button', { name: 'Change' })).toHaveFocus()
  })

  it('shows the form for a first address when the one that is changed was removed elsewhere', async () => {
    api.get.mockResolvedValue(setUp())
    const panel = await show()
    press('Change')
    api.get.mockResolvedValue(statusOf())
    await act(async () => {
      document.dispatchEvent(new Event('visibilitychange'))
    })
    await waitFor(() => expect(panel).not.toHaveTextContent('This replaces'))
    expect(panel).toHaveTextContent('With an https address of your own')
    expect(screen.queryByRole('button', { name: 'Cancel' })).toBeNull()
  })

  it('says what a change replaces, and that devices lose their connection', async () => {
    api.get.mockResolvedValue(setUp())
    const panel = await show()
    press('Change')
    expect(panel).toHaveTextContent(`This replaces ${ORIGIN}. Devices that use it lose their connection.`)
  })

  it('does not say so of an address that stands under Network too', async () => {
    api.get.mockResolvedValue(setUp())
    const panel = await show([ORIGIN.toUpperCase()])
    press('Change')
    expect(panel).toHaveTextContent(`This replaces ${ORIGIN}.`)
    expect(panel).not.toHaveTextContent('lose their connection')
  })

  it('says after a removal that the address was removed', async () => {
    api.get.mockResolvedValue(setUp())
    api.remove.mockResolvedValue({ restarting: true, started_at: 't1' })
    await show()
    press('Remove')
    api.get.mockResolvedValue(statusOf({ started_at: 't2' }))
    fireEvent.click(dialog().getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(api.toast).toHaveBeenCalledWith({ title: 'The address was removed' }), { timeout: 5000 })
  }, 10_000)

  it('shows it, and prefills it to change', async () => {
    api.get.mockResolvedValue(setUp())
    const panel = await show()
    expect(panel).toHaveTextContent(ORIGIN)
    expect(panel).toHaveTextContent('In force.')
    press('Change')
    expect(field()).toHaveValue(ORIGIN)
    press('Cancel')
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('removes only after the dialog, and asks again for this page’s own address', async () => {
    api.get.mockResolvedValue(setUp())
    api.remove.mockRejectedValueOnce(refused('own_address', 'this page would lose its connection')).mockResolvedValue({ restarting: true, started_at: 't1' })
    await show()
    press('Remove')
    expect(screen.getByRole('dialog')).toHaveTextContent('lose their connection')
    expect(api.remove).not.toHaveBeenCalled()
    fireEvent.click(dialog().getByRole('button', { name: 'Remove' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Go ahead' }))
    expect(await screen.findByText(/no longer served/)).toBeInTheDocument()
    expect(api.remove.mock.calls.map(([leave]) => leave as boolean)).toEqual([false, true])
    expect(screen.getByText('sessionbay login')).toBeInTheDocument()
  })

  it('says that an address under Network stays', async () => {
    api.get.mockResolvedValue(setUp())
    await show([ORIGIN])
    press('Remove')
    expect(screen.getByRole('dialog')).toHaveTextContent('also stands under Network')
  })

  it('leaves the record of a newer version alone', async () => {
    api.get.mockResolvedValue(statusOf({ problem: 'made by a newer version', newer: true }))
    show()
    expect(await screen.findByRole('alert')).toHaveTextContent('made by a newer version')
    expect(screen.getByText(/Update SessionBay/)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Remove' })).toBeNull()
  })

  it('says that no check has proven the address', async () => {
    api.get.mockResolvedValue(statusOf({ way: 'other', origin: 'https://yard.example', unproven: true }))
    show()
    expect(await screen.findByText(/No check has found this SessionBay there/)).toBeInTheDocument()
  })

  it('shows a problem with a way to remove it, and no form', async () => {
    api.get.mockResolvedValue(statusOf({ problem: 'the record is no record' }))
    api.remove.mockResolvedValue(saved)
    await show()
    expect(screen.getByRole('alert')).toHaveTextContent('the record is no record')
    expect(screen.queryByRole('textbox')).toBeNull()
    press('Remove')
    fireEvent.click(dialog().getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith(false, expect.any(AbortSignal)))
  })
})

describe('Address: a way that the page was opened with', () => {
  const open = async (way: 'tailscale' | 'other', more: Parameters<typeof statusOf>[0]) => {
    api.get.mockResolvedValue(statusOf(more))
    renderInRouter(() => <RemoteSettings way={way} toast={api.toast} onRestarted={api.restarted} />)
    await screen.findByRole('region', { name: 'Log in a device' })
  }

  it('is chosen already, with its steps', async () => {
    await open('other', { ways: ['tailscale', 'other'] })
    expect(screen.getByRole('radio', { name: /^Other/ })).toBeChecked()
    expect(field()).toBeInTheDocument()
  })

  it('is ignored where it cannot be set up here', async () => {
    await open('tailscale', { ways: ['cloudflare', 'other'] })
    for (const radio of screen.getAllByRole('radio')) expect(radio).not.toBeChecked()
  })
})
