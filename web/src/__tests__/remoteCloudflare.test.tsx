import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { CloudflareState } from '../api/remote'
import { APIError } from '../api/types'
import { RemoteSettings } from '../components/remote/RemoteSettings'
import { cloudflareOf, ORIGIN, RULE, statusOf, tunnelSetUp } from './remoteFixtures'
import { renderInRouter } from './renderInRouter'

const api = vi.hoisted(() => ({ get: vi.fn(), set: vi.fn(), remove: vi.fn(), look: vi.fn(), code: vi.fn(), tailscale: vi.fn(), cloudflare: vi.fn(), leftovers: vi.fn(), names: vi.fn(), toast: vi.fn(), restarted: vi.fn(), copy: vi.fn() }))
vi.mock('../api/client', () => ({ getRemote: api.get, setRemote: api.set, removeRemote: api.remove, lookAtRemote: api.look, makeLoginCode: api.code, getTailscale: api.tailscale, clearLeftovers: api.leftovers, forgetTunnelNames: api.names, getCloudflare: api.cloudflare }))
vi.mock('../lib/clipboard', () => ({ writeClipboardText: api.copy, copyToast: () => ({ title: 'Copied to clipboard' }) }))

const WAYS = ['tailscale', 'cloudflare', 'other'] as const
const all = () => statusOf({ ways: [...WAYS] })
beforeEach(() => {
  Object.values(api).forEach((mock) => mock.mockReset())
  api.get.mockResolvedValue(all())
  api.cloudflare.mockResolvedValue(cloudflareOf())
  api.copy.mockResolvedValue(true)
})
afterEach(cleanup)

async function show() {
  renderInRouter(() => <RemoteSettings toast={api.toast} onRestarted={api.restarted} />)
  await screen.findByRole('region', { name: 'Log in a device' })
  return screen.getByRole('region', { name: 'Address' })
}
const press = (name: string) => fireEvent.click(screen.getByRole('button', { name }))
const choose = () => fireEvent.click(screen.getByRole('radio', { name: /^Cloudflare/ }))
const box = (name: RegExp) => screen.getByRole('textbox', { name })
const type = (name: RegExp, value: string) => fireEvent.change(box(name), { target: { value } })
const LABELS = { address: /address of this SessionBay/i, team: /^Team name/, audience: /AUD/, email: /e-mail/i }
function fill(origin = ORIGIN) {
  type(LABELS.address, origin)
  type(LABELS.team, RULE.team)
  type(LABELS.audience, RULE.audience)
  type(LABELS.email, RULE.email)
}
async function ready() {
  const panel = await show()
  choose()
  await screen.findByRole('button', { name: 'Set up' })
  return panel
}
const refused = (reason: string, says: string, status = 409, command?: string) => new APIError(says, status, { reason: reason || undefined, error: says, command })
const saved = { restarting: false, started_at: 't1' }
const sent = (more = {}) => ({ way: 'cloudflare', origin: ORIGIN, ...RULE, anyway: false, leave: false, ...more })

describe('the choice of Cloudflare', () => {
  it('says what it takes, and asks nothing before a choice', async () => {
    await show()
    const radio = screen.getByRole('radio', { name: /^Cloudflare/ })
    expect(radio).toHaveAccessibleName(/No app on the phone\. Needs a domain at Cloudflare, which can read the traffic\./)
    expect(radio).not.toBeChecked()
    expect(api.cloudflare).not.toHaveBeenCalled()
  })

  it('is a choice also without Tailscale', async () => {
    api.get.mockResolvedValue(statusOf({ ways: ['cloudflare', 'other'] }))
    await show()
    expect(screen.getByRole('radio', { name: /^Cloudflare/ })).toBeInTheDocument()
    expect(screen.queryByRole('textbox')).toBeNull()
  })
})

describe('what is missing', () => {
  it.each<[CloudflareState, string, string | undefined, string | undefined]>([
    ['missing', 'Install cloudflared on this computer', undefined, 'https://developers.cloudflare.com/x'],
    ['signed_out', 'Sign cloudflared in on this computer', 'cloudflared tunnel login', undefined],
    ['no_service', 'The tunnel runs as a service of your user', undefined, undefined],
    ['no_socket', 'The path of the data folder is too long', undefined, undefined],
  ])('says for %s what to do, and offers no form', async (state, says, command, link) => {
    api.cloudflare.mockResolvedValue({ state, do: says, command, link })
    const panel = await show()
    choose()
    await waitFor(() => expect(panel).toHaveTextContent(says))
    expect(screen.queryByRole('textbox')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Look again' })).toBeEnabled()
    if (command) {
      press('Copy the command')
      expect(api.copy).toHaveBeenCalledWith(command)
    }
    if (link) expect(within(panel).getByRole('link', { name: link })).toHaveAttribute('href', link)
  })

  it('shows that it asks, and says why it could not', async () => {
    api.cloudflare.mockRejectedValue(refused('', 'this version has no such way', 400))
    await show()
    choose()
    expect(screen.getByText('Asking this computer…')).toBeInTheDocument()
    expect(await screen.findByRole('alert')).toHaveTextContent('no such way')
  })

  it('asks again on Look again, and then shows the form', async () => {
    api.cloudflare.mockResolvedValueOnce({ state: 'signed_out', do: 'Sign in' })
    await show()
    choose()
    const again = await screen.findByRole('button', { name: 'Look again' })
    await waitFor(() => expect(api.cloudflare).toHaveBeenCalledTimes(1))
    again.focus()
    fireEvent.click(again)
    await screen.findByRole('button', { name: 'Set up' })
    expect(screen.getByRole('button', { name: 'Look again' })).toHaveFocus()
  })
})

describe('the form', () => {
  it('has labelled fields, the address first', async () => {
    await ready()
    const fields = screen.getAllByRole('textbox')
    expect(fields).toHaveLength(4)
    expect(fields[0]).toHaveAccessibleName(LABELS.address)
    expect(fields[1]).toHaveAccessibleName(LABELS.team)
    expect(fields[2]).toHaveAccessibleName(LABELS.audience)
    expect(fields[3]).toHaveAccessibleName(LABELS.email)
    expect(screen.getByRole('button', { name: 'Set up' })).toBeDisabled()
  })

  it('says how to make the Access application, with the hostname to copy', async () => {
    const panel = await ready()
    expect(within(panel).getByRole('link', { name: 'https://one.dash.cloudflare.com' })).toHaveAttribute('href', 'https://one.dash.cloudflare.com')
    expect(within(panel).getByRole('list')).toHaveTextContent('Self-hosted and private')
    expect(screen.queryByRole('button', { name: 'Copy the name' })).toBeNull()
    type(LABELS.address, ' https://SessionBay.Example.com/ ')
    press('Copy the name')
    expect(api.copy).toHaveBeenCalledWith('sessionbay.example.com')
  })

  it('shows no hostname for what is none', async () => {
    await ready()
    for (const value of ['sessionbay', 'https://', 'not a name']) {
      type(LABELS.address, value)
      expect(screen.queryByRole('button', { name: 'Copy the name' })).toBeNull()
    }
  })

  it('sends what was typed, and says that it can take a minute', async () => {
    api.set.mockReturnValue(new Promise(() => {}))
    await ready()
    fill(`  ${ORIGIN} `)
    press('Set up')
    expect(await screen.findByText(/this can take about a minute/)).toHaveAttribute('role', 'status')
    expect(api.set).toHaveBeenCalledWith(sent(), expect.any(AbortSignal))
    expect(screen.getByRole('button', { name: 'Set up' })).toBeDisabled()
    expect(box(LABELS.address)).toHaveAttribute('readonly')
  })
})

describe('refusals', () => {
  const stay = () => {
    expect(box(LABELS.address)).toHaveValue(ORIGIN)
    expect(box(LABELS.team)).toHaveValue(RULE.team)
    expect(box(LABELS.audience)).toHaveValue(RULE.audience)
    expect(box(LABELS.email)).toHaveValue(RULE.email)
  }

  it('announces a wrong value, and keeps what was typed', async () => {
    api.set.mockRejectedValue(refused('', 'the team is a name such as my-team', 400))
    await ready()
    fill()
    press('Set up')
    expect(await screen.findByRole('alert')).toHaveTextContent('Not changed: the team is a name such as my-team')
    stay()
  })

  it.each([
    ['cloudflare_not_ready', 'cloudflared or its service did not do it', 'do what it says'],
    ['team_unknown', 'Cloudflare gave no keys for the team', 'Zero Trust'],
    ['tunnel_exists', 'there is a tunnel already: remove that address first', 'remove that address'],
    ['restart_first', 'restart SessionBay first', 'restart SessionBay'],
    ['name_taken', 'the DNS has a record for this name already: take another name', 'take another name'],
    ['other_domain', 'this name is not in the domain: take a name in your domain', 'in your domain'],
    ['no_access_rule', 'Cloudflare Access does not guard this address', 'Access application'],
    ['something_else', 'something else than the sign-in of your team answers', 'team name'],
    ['leftover', 'the list cannot be read', 'sessionbay doctor'],
    ['half_done', 'SessionBay could not restart, and could not put back', 'could not put back'],
    ['no_restart', 'SessionBay could not restart, so everything stays', 'stays'],
  ])('says for %s what happened, offers no "anyway", and looks again', async (reason, says, next) => {
    api.set.mockRejectedValue(refused(reason, says))
    const panel = await ready()
    fill()
    const reads = api.get.mock.calls.length
    press('Set up')
    const alert = await screen.findByRole('alert')
    expect(alert).toHaveTextContent(says)
    expect(alert.textContent?.toLowerCase()).toContain(next.toLowerCase())
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(panel).not.toHaveTextContent('Save anyway')
    // A tunnel may be left, and the machine may be no longer ready.
    await waitFor(() => expect(api.get.mock.calls.length).toBeGreaterThan(reads))
    await waitFor(() => expect(api.cloudflare).toHaveBeenCalledTimes(2))
  })

  it('never offers "anyway" for a sign-in in front, which is what Access is', async () => {
    api.set.mockRejectedValue(refused('sign_in', 'a sign-in stands in front'))
    await ready()
    fill()
    press('Set up')
    await screen.findByRole('alert')
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('gives the command to copy, and keeps the values while cloudflared is signed out', async () => {
    api.set.mockRejectedValue(refused('cloudflare_not_ready', 'Sign cloudflared in', 409, 'cloudflared tunnel login'))
    await ready()
    fill()
    api.cloudflare.mockResolvedValue({ state: 'signed_out', do: 'Sign cloudflared in' })
    press('Set up')
    const alert = await screen.findByRole('alert')
    fireEvent.click(within(alert).getByRole('button', { name: 'Copy the command' }))
    expect(api.copy).toHaveBeenCalledWith('cloudflared tunnel login')
    await waitFor(() => expect(screen.queryByRole('textbox')).toBeNull())
    api.cloudflare.mockResolvedValue(cloudflareOf())
    press('Look again')
    await screen.findByRole('button', { name: 'Set up' })
    stay()
  })

  it('says after a failed setup that trying again goes on with the tunnel', async () => {
    api.set.mockRejectedValue(refused('unreachable', 'this address could not be reached'))
    await ready()
    fill()
    api.get.mockResolvedValue(statusOf({ ways: [...WAYS], leftovers: [{ way: 'cloudflare', origin: ORIGIN, command: 'cloudflared tunnel delete -f abc' }] }))
    press('Set up')
    await screen.findByRole('dialog')
    press('Cancel')
    const left = await screen.findByRole('group', { name: 'Left behind' })
    expect(left).toHaveTextContent('goes on with this tunnel')
    stay()
  })

  it.each(['unreachable', 'untrusted_certificate', 'no_connection'])('saves after %s only after a yes', async (reason) => {
    api.set.mockRejectedValueOnce(refused(reason, 'it could not be checked')).mockResolvedValue(saved)
    await ready()
    fill()
    press('Set up')
    expect(await screen.findByRole('dialog')).toHaveTextContent('It can take some minutes')
    expect(api.set).toHaveBeenCalledTimes(1)
    press('Save anyway')
    await waitFor(() => expect(api.set).toHaveBeenLastCalledWith(sent({ anyway: true }), expect.any(AbortSignal)))
  })

  it('sends nothing more after a no', async () => {
    api.set.mockRejectedValue(refused('own_address', 'this page would lose its connection'))
    await ready()
    fill()
    press('Set up')
    expect(await screen.findByRole('dialog')).toHaveTextContent('may be cut off')
    press('Cancel')
    expect(api.set).toHaveBeenCalledTimes(1)
    stay()
  })
})

describe('success', () => {
  it('waits for the restart', async () => {
    api.set.mockResolvedValue({ restarting: true, started_at: 't1' })
    await ready()
    fill()
    press('Set up')
    expect(await screen.findByText(/SessionBay restarts/)).toBeInTheDocument()
    api.get.mockResolvedValue(tunnelSetUp({ started_at: 't2' }))
    await waitFor(() => expect(api.restarted).toHaveBeenCalled(), { timeout: 5000 })
    await waitFor(() => expect(screen.getByRole('region', { name: 'Address' })).toHaveTextContent('A tunnel of Cloudflare leads it to this SessionBay'))
  }, 10_000)

  it('says what to do where SessionBay cannot restart itself', async () => {
    api.set.mockResolvedValue({ ...saved, how: 'start sessionbay serve again' })
    await ready()
    fill()
    press('Set up')
    expect(await screen.findByText(/start sessionbay serve again/)).toHaveAttribute('role', 'status')
  })
})

describe('a tunnel that is set up', () => {
  beforeEach(() => {
    api.get.mockResolvedValue(tunnelSetUp())
    api.cloudflare.mockResolvedValue(cloudflareOf({ origin: ORIGIN, rule: RULE }))
  })
  async function change() {
    const panel = await show()
    press('Change')
    await screen.findByRole('button', { name: 'Change who comes through' })
    return panel
  }

  it('fills the form, and says that only who comes through changes', async () => {
    const panel = await change()
    expect(screen.getByRole('radio', { name: /^Cloudflare/ })).toHaveFocus()
    expect(box(LABELS.address)).toHaveValue(ORIGIN)
    expect(box(LABELS.address)).toHaveAttribute('readonly')
    expect(box(LABELS.team)).toHaveValue(RULE.team)
    expect(box(LABELS.audience)).toHaveValue(RULE.audience)
    expect(box(LABELS.email)).toHaveValue(RULE.email)
    expect(panel).not.toHaveTextContent('lose their connection')
    expect(screen.queryByRole('button', { name: 'Set up' })).toBeNull()
  })

  it('sends the changed rule, and keeps an emptied field empty', async () => {
    api.set.mockResolvedValue(saved)
    await change()
    type(LABELS.email, '')
    expect(box(LABELS.email)).toHaveValue('')
    expect(screen.getByRole('button', { name: 'Change who comes through' })).toBeDisabled()
    type(LABELS.email, 'other@example.com')
    press('Change who comes through')
    await waitFor(() => expect(api.set).toHaveBeenCalledWith(sent({ email: 'other@example.com' }), expect.any(AbortSignal)))
  })

  it('asks before this very page has to pass the new rule, and says to load it again', async () => {
    const here = `https://${window.location.host}`
    api.get.mockResolvedValue(tunnelSetUp({ origin: here }))
    api.cloudflare.mockResolvedValue(cloudflareOf({ origin: here, rule: RULE }))
    api.set.mockRejectedValueOnce(refused('own_address', 'this page has to pass the new rule to come back')).mockResolvedValue({ restarting: true, started_at: 't1' })
    await change()
    press('Change who comes through')
    expect(await screen.findByRole('dialog')).toHaveTextContent('pass the new rule')
    press('Go ahead')
    expect(await screen.findByRole('button', { name: 'Load the page again' })).toBeInTheDocument()
    expect(screen.getByRole('region', { name: 'Address' })).not.toHaveTextContent('no longer served')
  })

  it('names before removal what the user deletes at Cloudflare', async () => {
    await show()
    press('Remove')
    const dialog = screen.getByRole('dialog')
    for (const says of ['After that', 'DNS record of sessionbay.example.com', 'Access application', '~/.cloudflared/cert.pem', 'if nothing else uses it']) expect(dialog).toHaveTextContent(says)
    expect(dialog).not.toHaveTextContent('proxy')
    expect(api.remove).not.toHaveBeenCalled()
  })

  it('says it also where this page loses its address', async () => {
    api.remove.mockRejectedValueOnce(refused('own_address', 'this page would lose its connection')).mockResolvedValue({ restarting: true, started_at: 't1' })
    const panel = await show()
    press('Remove')
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Remove' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Go ahead' }))
    await waitFor(() => expect(panel).toHaveTextContent('DNS record of sessionbay.example.com'))
  })
})

describe('a tunnel that is left', () => {
  const left = { way: 'cloudflare' as const, origin: ORIGIN, command: 'cloudflared tunnel delete -f abc' }
  beforeEach(() => api.get.mockResolvedValue(statusOf({ ways: [...WAYS], leftovers: [left] })))
  const region = () => screen.getByRole('group', { name: 'Left behind' })

  it('says that setting up again goes on with it, and how to take it away', async () => {
    await show()
    expect(region()).toHaveTextContent('try again with the same name')
    expect(region()).not.toHaveTextContent('Tailscale')
    fireEvent.click(within(region()).getByRole('button', { name: 'Copy the command' }))
    expect(api.copy).toHaveBeenCalledWith(left.command)
  })

  it('says why it could not be taken away', async () => {
    api.leftovers.mockRejectedValue(refused('cloudflare_not_ready', 'cloudflared is not installed'))
    await show()
    press('Take it away')
    expect(await screen.findByRole('alert')).toHaveTextContent('cloudflared is not installed')
  })

  it('forgets only after a yes, and says where it stays', async () => {
    api.leftovers.mockResolvedValue(undefined)
    await show()
    press('Forget')
    expect(screen.getByRole('dialog')).toHaveTextContent('stays at Cloudflare')
    expect(api.leftovers).not.toHaveBeenCalled()
    fireEvent.click(within(screen.getByRole('dialog')).getByRole('button', { name: 'Forget' }))
    await waitFor(() => expect(api.leftovers).toHaveBeenCalledWith(true))
  })
})

describe('the names that only the user can delete', () => {
  const region = () => screen.getByRole('group', { name: 'Still to delete' })
  const left = { way: 'cloudflare' as const, origin: ORIGIN, command: 'cloudflared tunnel delete -f abc' }

  it('are named until the user has deleted them, also with another address', async () => {
    api.get.mockResolvedValue(statusOf({ way: 'other', origin: 'https://other.example.com', ways: [...WAYS], names: ['old.example.com', 'sessionbay.example.com'] }))
    api.names.mockResolvedValue(undefined)
    await show()
    for (const says of ['old.example.com', 'sessionbay.example.com', 'DNS record', 'Access application', '~/.cloudflared/cert.pem']) expect(region()).toHaveTextContent(says)
    api.get.mockResolvedValue(statusOf({ ways: [...WAYS] }))
    press('I have deleted them')
    await waitFor(() => expect(screen.queryByRole('group', { name: 'Still to delete' })).toBeNull())
    expect(api.names).toHaveBeenCalledOnce()
  })

  it.each([{ way: 'cloudflare' as const, origin: ORIGIN }, { leftovers: [left] }])('do not send the file away that is still needed', async (more) => {
    api.get.mockResolvedValue(statusOf({ ways: [...WAYS], names: ['old.example.com'], ...more }))
    await show()
    expect(region()).not.toHaveTextContent('cert.pem')
  })

  it('stay when SessionBay could not note it', async () => {
    api.get.mockResolvedValue(statusOf({ ways: [...WAYS], names: ['old.example.com'] }))
    api.names.mockRejectedValue(refused('check_runs', 'being changed already'))
    await show()
    press('I have deleted them')
    expect(await screen.findByRole('alert')).toHaveTextContent('being changed already')
  })
})
