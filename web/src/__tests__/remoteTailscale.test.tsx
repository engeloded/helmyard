import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { TailscaleState } from '../api/remote'
import { APIError } from '../api/types'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { statusOf, TAILNET, TAILNET_443, tailnetSetUp, tailscaleOf } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn(), remove: vi.fn(), look: vi.fn(), code: vi.fn(), tailscale: vi.fn(), leftovers: vi.fn(), toast: vi.fn(), restarted: vi.fn(), copy: vi.fn() }))
vi.mock('../api/client', () => ({ getRemote: api.get, setRemote: api.set, removeRemote: api.remove, lookAtRemote: api.look, makeLoginCode: api.code, getTailscale: api.tailscale, clearLeftovers: api.leftovers }))
vi.mock('../lib/clipboard', () => ({ writeClipboardText: api.copy, copyToast: () => ({ title: 'Copied to clipboard' }) }))

const both = () => statusOf({ ways: ['tailscale', 'other'] })
beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(both())
  api.tailscale.mockResolvedValue(tailscaleOf())
  api.copy.mockResolvedValue(true)
})
afterEach(cleanup)

async function show() {
  renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.restarted} />)
  await screen.findByRole('region', { name: 'Log in a device' })
  return screen.getByRole('region', { name: 'Address' })
}
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const choose = (name: RegExp) => fireEvent.click(screen.getByRole('radio', { name }))
const tailscale = () => choose(/^Tailscale/)
const port = (n: number) => screen.getByRole('radio', { name: new RegExp(`^Port ${n}`) })
async function ready() {
  const panel = await show()
  tailscale()
  await screen.findByRole('button', { name: 'Set up' })
  return panel
}
const refused = (reason: string, says: string) =>
  new APIError(says, 409, { reason, error: says, command: reason === 'tailscale_denied' ? 'sudo tailscale set --operator=sam' : undefined })
const saved = { restarting: false, started_at: 't1' }

describe('the choice of the way', () => {
  it('suggests Tailscale, and runs nothing before a choice', async () => {
    const panel = await show()
    expect(screen.getByRole('radio', { name: /^Tailscale/ })).toHaveAccessibleName(/Suggested/)
    expect(screen.getByRole('radio', { name: /^Other/ })).not.toBeChecked()
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(api.tailscale).not.toHaveBeenCalled()
    expect(panel).not.toHaveTextContent('Asking Tailscale')
  })

  it('shows the form of an own address for Other', async () => {
    await show()
    choose(/^Other/)
    expect(screen.getByRole('textbox', { name: 'Your https address' })).toBeInTheDocument()
    expect(api.tailscale).not.toHaveBeenCalled()
  })

  it('is not there where only Other can be set up', async () => {
    api.get.mockResolvedValue(statusOf())
    await show()
    expect(screen.queryByRole('radio')).toBeNull()
  })
})

describe('what is missing', () => {
  it.each<[TailscaleState, string, string | undefined, string | undefined]>([
    ['missing', 'Install Tailscale on this computer and on your phone', undefined, 'https://tailscale.com/download'],
    ['signed_out', 'Sign this computer in to Tailscale', 'sudo tailscale up', undefined],
    ['stopped', 'Turn Tailscale on', 'sudo tailscale up', undefined],
    ['no_https', 'Turn on MagicDNS and HTTPS certificates', undefined, 'https://login.tailscale.com/admin/dns'],
  ])('says for %s what to do', async (state, says, command, link) => {
    api.tailscale.mockResolvedValue({ state, do: says, command, link, ports: [] })
    const panel = await show()
    tailscale()
    await waitFor(() => expect(panel).toHaveTextContent(says))
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
    if (command) {
      expect(screen.getByText(command)).toBeInTheDocument()
      press('Copy the command')
      expect(api.copy).toHaveBeenCalledWith(command)
    } else expect(screen.queryByRole('button', { name: 'Copy the command' })).toBeNull()
    if (link) expect(within(panel).getByRole('link', { name: link })).toHaveAttribute('href', link)
  })

  it('asks again only on Look again, and keeps the focus there', async () => {
    api.tailscale.mockResolvedValueOnce({ state: 'signed_out', do: 'Sign in', ports: [] })
    await show()
    tailscale()
    const again = await screen.findByRole('button', { name: 'Look again' })
    expect(api.tailscale).toHaveBeenCalledTimes(1)
    again.focus()
    fireEvent.click(again)
    await screen.findByRole('button', { name: 'Set up' })
    expect(screen.getByRole('button', { name: 'Look again' })).toHaveFocus()
    expect(api.tailscale).toHaveBeenCalledTimes(2)
  })

  it('shows that it asks', async () => {
    api.tailscale.mockReturnValue(new Promise(() => {}))
    await show()
    tailscale()
    expect(screen.getByText('Asking Tailscale…')).toBeInTheDocument()
  })

  it('says that Tailscale could not be asked, with the command that allows it', async () => {
    api.tailscale.mockRejectedValue(refused('tailscale_denied', 'Tailscale does not let your user. Allow it once: sudo tailscale set --operator=sam'))
    await show()
    tailscale()
    expect(await screen.findByRole('alert')).toHaveTextContent('does not let your user')
    expect(screen.getByText('sudo tailscale set --operator=sam')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Look again' })).toBeEnabled()
  })
})

describe('the port', () => {
  it('suggests 7443, and offers 443', async () => {
    const panel = await ready()
    expect(port(7443)).toBeChecked()
    expect(port(443)).toBeEnabled()
    expect(panel).toHaveTextContent('public lists of certificates')
    expect(panel).toHaveTextContent('can run programs on this computer as you')
    expect(panel).toHaveTextContent('about a minute')
    expect(panel).not.toHaveTextContent('login cookie')
  })

  it.each([
    ['foreign', 'something else'],
    ['public', 'Funnel'],
  ] as const)('shows a %s port as taken, and takes the other', async (entry, says) => {
    api.tailscale.mockResolvedValue(tailscaleOf({ ports: [{ port: 7443, origin: TAILNET, entry }, { port: 443, origin: TAILNET_443, entry: 'ours' }] }))
    const panel = await ready()
    expect(port(7443)).toBeDisabled()
    expect(port(7443)).toHaveAccessibleName(new RegExp(`Taken.*${says}`))
    expect(port(443)).toBeChecked()
    expect(port(443)).toHaveAccessibleName(/Already leads here/)
    expect(panel).toHaveTextContent('login cookie')
  })

  it('offers nothing to set up when both are taken', async () => {
    api.tailscale.mockResolvedValue(tailscaleOf({ ports: [{ port: 7443, origin: TAILNET, entry: 'foreign' }, { port: 443, origin: TAILNET_443, entry: 'foreign' }] }))
    const panel = await show()
    tailscale()
    await waitFor(() => expect(panel).toHaveTextContent('Both ports are taken'))
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
  })
})

describe('setting up', () => {
  it('sends the chosen port, and says that it can take a minute', async () => {
    api.set.mockReturnValue(new Promise(() => {}))
    await ready()
    fireEvent.click(port(443))
    press('Set up')
    expect(await screen.findByText(/this can take about a minute/)).toHaveAttribute('role', 'status')
    expect(api.set).toHaveBeenCalledWith({ way: 'tailscale', port: 443, anyway: false, leave: false }, expect.any(AbortSignal))
    expect(screen.getByRole('button', { name: 'Set up' })).toBeDisabled()
  })

  it.each([
    ['tailscale_not_ready', 'Turn Tailscale on', 'do what it says'],
    ['port_taken', 'Tailscale serves something else at this port', 'Choose the other port'],
    ['funnel', 'Funnel opens this port', 'turn Funnel off'],
    ['leftover', 'the list cannot be read', 'sessionbay doctor'],
    ['something_else', 'something else answers', 'tailscale serve status'],
    ['host_changed', 'changes the name of the host', 'sessionbay doctor'],
    ['check_runs', 'being changed already', 'Wait some seconds'],
    ['newer_record', 'made by a newer version', 'Update SessionBay'],
    ['broken_record', 'the record is broken', 'Remove the record'],
    ['invalid_config', 'the file is not valid', 'Settings, under File'],
    ['editor_busy', 'VS Code is being installed', 'when that is done'],
    ['listen_not_reached', 'would not be reached', 'under Network'],
    ['listen_not_free', 'could not start at', 'under Network'],
    ['other_port', 'another port than', 'under Network'],
  ])('says for %s what happened and what next', async (reason, says, next) => {
    api.set.mockRejectedValue(refused(reason, says))
    await ready()
    press('Set up')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(`Not changed: ${says}`)
    expect(alert.textContent?.toLowerCase()).toContain(next.toLowerCase())
    expect(screen.queryByRole('dialog')).toBeNull()
    // The ports may have changed meanwhile.
    await waitFor(() => expect(api.tailscale).toHaveBeenCalledTimes(2))
  })

  it('gives the command to copy when Tailscale refuses the user', async () => {
    api.set.mockRejectedValue(refused('tailscale_denied', 'not allowed. Allow it once: sudo tailscale set --operator=sam'))
    await ready()
    press('Set up')
    const alert = await screen.findByRole('alert')
    // Once, in the box it is copied from.
    expect(within(alert).getByText(/sudo tailscale set/)).toHaveTextContent(/^sudo tailscale set --operator=sam$/)
    fireEvent.click(within(alert).getByRole('button', { name: 'Copy the command' }))
    expect(api.copy).toHaveBeenCalledWith('sudo tailscale set --operator=sam')
  })

  it.each(['sign_in', 'unreachable', 'untrusted_certificate'])('saves after %s only after a yes', async (reason) => {
    api.set.mockRejectedValueOnce(refused(reason, 'it could not be checked')).mockResolvedValue(saved)
    await ready()
    press('Set up')
    expect(await screen.findByRole('dialog')).toHaveTextContent('certificate can take a minute')
    press('Save anyway')
    await waitFor(() => expect(api.set).toHaveBeenLastCalledWith({ way: 'tailscale', port: 7443, anyway: true, leave: false }, expect.any(AbortSignal)))
  })

  it('says where to go on when this page loses its address', async () => {
    api.set.mockRejectedValueOnce(refused('own_address', 'this page would lose its connection')).mockResolvedValue({ restarting: true, started_at: 't1' })
    await ready()
    press('Set up')
    fireEvent.click(await screen.findByRole('button', { name: 'Go ahead' }))
    expect(await screen.findByRole('link', { name: TAILNET })).toHaveAttribute('href', `${TAILNET}/settings/remote`)
  })

  it('waits for the restart, then offers a QR code', async () => {
    api.set.mockResolvedValue({ restarting: true, started_at: 't1' })
    await ready()
    press('Set up')
    expect(await screen.findByText(/SessionBay restarts/)).toBeInTheDocument()
    api.get.mockResolvedValue(tailnetSetUp({ started_at: 't2' }))
    await waitFor(() => expect(api.restarted).toHaveBeenCalled(), { timeout: 5000 })
    expect(await screen.findByRole('button', { name: 'Show a login code' })).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Address' })).toHaveTextContent('Tailscale leads it to this SessionBay')
  }, 10_000)
})

describe('set up through Tailscale', () => {
  it('asks Tailscale only after Change, with the focus on the way in force', async () => {
    api.get.mockResolvedValue(tailnetSetUp())
    const panel = await show()
    expect(api.tailscale).not.toHaveBeenCalled()
    press('Change')
    expect(screen.getByRole('radio', { name: /^Tailscale/ })).toHaveFocus()
    expect(panel).toHaveTextContent(`This replaces ${TAILNET}`)
    await screen.findByRole('button', { name: 'Set up' })
    choose(/^Other/)
    expect(screen.getByRole('textbox')).toHaveValue('')
    press('Cancel')
    expect(screen.getByRole('button', { name: 'Change' })).toHaveFocus()
  })

  it('says what removing takes away', async () => {
    api.get.mockResolvedValue(tailnetSetUp())
    api.remove.mockResolvedValue(saved)
    api.look.mockResolvedValue(undefined)
    await show()
    press('Remove')
    expect(screen.getByRole('dialog')).toHaveTextContent('takes away the Tailscale entry that it made')
    expect(screen.getByRole('dialog')).not.toHaveTextContent('proxy')
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(api.remove).toHaveBeenCalledWith(false, expect.any(AbortSignal)))
  })

  it('looks before removal, and says that the entry of another name stays', async () => {
    api.get.mockResolvedValue(tailnetSetUp())
    api.look.mockResolvedValue(undefined)
    await show()
    api.get.mockResolvedValue({ ...tailnetSetUp(), out_of_reach: { way: 'tailscale', origin: 'https://old.example.com:7443', command: 'tailscale serve --https=7443 off' } })
    press('Remove')
    const dialog = screen.getByRole('dialog')
    await waitFor(() => expect(dialog).toHaveTextContent('The Tailscale entry stays'))
    expect(api.look).toHaveBeenCalledOnce()
    expect(dialog).toHaveTextContent('tailscale serve --https=7443 off')
    expect(dialog).not.toHaveTextContent('takes away')
  })

  it('says that a public address is closed until that is undone', async () => {
    const warning = 'Tailscale Funnel opens port 7443 to the whole internet, so SessionBay has closed this address: turn Funnel off for it'
    api.get.mockResolvedValue(tailnetSetUp({ warning, origins: [] }))
    const panel = await show()
    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent('This address is closed')
    expect(alert).toHaveTextContent(warning)
    expect(panel).not.toHaveTextContent('In force.')
    expect(screen.getByRole('region', { name: 'Log in a device' })).toHaveTextContent('no QR code while the address is closed')
    // The daemon looks first. What it finds is in the status that is read after it.
    api.look.mockImplementation(() => {
      api.get.mockResolvedValue(tailnetSetUp())
      return Promise.resolve()
    })
    press('Look again')
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
    expect(api.look).toHaveBeenCalledTimes(1)
    expect(panel).toHaveTextContent('In force.')
  })

  it('says when Tailscale could not be asked again', async () => {
    api.get.mockResolvedValue(tailnetSetUp({ warning: 'Tailscale Funnel opens it', origins: [] }))
    api.look.mockRejectedValue(refused('tailscale_not_ready', 'Tailscale did not do it'))
    await show()
    press('Look again')
    await waitFor(() => expect(api.toast).toHaveBeenCalledWith(expect.objectContaining({ description: 'Tailscale did not do it' })))
    expect(screen.getByRole('alert')).toHaveTextContent('This address is closed')
    expect(screen.getByRole('button', { name: 'Look again' })).toBeEnabled()
  })

  it('shows another warning without calling the address closed', async () => {
    api.get.mockResolvedValue(tailnetSetUp({ warning: 'Tailscale does not serve this address any more: set it up again' }))
    await show()
    expect(screen.getByRole('alert')).toHaveTextContent('does not serve this address')
    expect(screen.getByRole('alert')).not.toHaveTextContent('closed')
  })
})

describe('leftovers', () => {
  const left = { way: 'tailscale' as const, origin: TAILNET, command: 'tailscale serve --https=7443 off' }
  beforeEach(() => api.get.mockResolvedValue(statusOf({ ways: ['tailscale', 'other'], leftovers: [left] })))
  const region = () => screen.getByRole('group', { name: 'Left behind' })

  it('says what is left, and how to take it away by hand', async () => {
    await show()
    expect(region()).toHaveTextContent(TAILNET)
    fireEvent.click(within(region()).getByRole('button', { name: 'Copy the command' }))
    expect(api.copy).toHaveBeenCalledWith(left.command)
  })

  it('tries again', async () => {
    api.leftovers.mockResolvedValue(undefined)
    await show()
    api.get.mockResolvedValue(both())
    press('Try again')
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Left behind' })).toBeNull())
    expect(api.leftovers).toHaveBeenCalledWith(false)
    expect(screen.getByRole('heading', { name: 'Address' })).toHaveFocus()
  })

  it.each([
    ['tailscale_denied', 'not allowed. Allow it once: sudo tailscale set --operator=sam', 'sudo tailscale set --operator=sam'],
    ['tailscale_not_ready', 'tailscale is not installed', 'do what it says'],
    ['leftover', 'the list cannot be read', 'sessionbay doctor'],
    ['check_runs', 'being changed already', 'Wait some seconds'],
  ])('says for %s why it is still there', async (reason, says, next) => {
    api.leftovers.mockRejectedValue(refused(reason, says))
    await show()
    press('Try again')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(says.split(': ')[0])
    expect(alert).toHaveTextContent(next)
  })

  it('forgets only after a yes', async () => {
    api.leftovers.mockResolvedValue(undefined)
    await show()
    press('Forget')
    expect(screen.getByRole('dialog')).toHaveTextContent('stays in Tailscale')
    expect(api.leftovers).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Forget' }))
    await waitFor(() => expect(api.leftovers).toHaveBeenCalledWith(true))
  })
})
