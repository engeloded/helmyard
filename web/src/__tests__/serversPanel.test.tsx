import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { EnrollmentEvent, ServerStatus } from '../api/servers'
import { ServersPanel } from '../components/servers/ServersPanel'

const api = vi.hoisted(() => ({ openServerEnrollment: vi.fn(), removeServer: vi.fn(), lookForUpdate: vi.fn(), startUpdate: vi.fn() }))
vi.mock('../api/client', () => api)
vi.mock('../api/serverEnrollment', () => ({ openServerEnrollment: api.openServerEnrollment }))
const shell = vi.hoisted(() => ({ servers: undefined as unknown, refreshServers: vi.fn(), retryServer: vi.fn(), toast: vi.fn() }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const vm: ServerStatus = { key: 'kf3x9a', name: 'my-vm', address: 'me@box', state: 'online', version: '1.2.0', alerts: true }
const show = (...servers: ServerStatus[]) => {
  shell.servers = servers
  render(<ServersPanel />)
}
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))

const connection = { send: vi.fn(), close: vi.fn() }

beforeEach(() => {
  vi.stubGlobal('isSecureContext', true)
  for (const mock of [...Object.values(api), shell.refreshServers, shell.retryServer, shell.toast, ...Object.values(connection)]) mock.mockReset()
  api.openServerEnrollment.mockReturnValue(connection)
})
afterEach(() => vi.unstubAllGlobals())

const begin = (address: string, ownSSH = false) => {
  press('Add server')
  const form = within(screen.getByRole('dialog', { name: 'Add server' }))
  fireEvent.change(form.getByLabelText('SSH address'), { target: { value: address } })
  if (ownSSH) fireEvent.click(form.getByLabelText(/Use existing SSH setup/))
  press('Connect over SSH')
  return form
}

const receive = (event: EnrollmentEvent) => act(() => {
  const onEvent = api.openServerEnrollment.mock.lastCall?.[1]
  onEvent(event)
})

it('forwards SSH prompts, then enrolls only after approval of the exact key', () => {
  show()
  const form = begin('ssh://me@box:2222')
  expect(api.openServerEnrollment).toHaveBeenCalledWith({ address: 'ssh://me@box:2222' }, expect.any(Function))
  receive({ type: 'notice', text: 'Touch the security key.' })
  expect(form.getByRole('status')).toHaveTextContent('Touch the security key.')
  expect(connection.send).not.toHaveBeenCalled()
  receive({ type: 'prompt', id: 'host', kind: 'confirm', text: 'Host fingerprint SHA256:fixture' })
  expect(form.getByText(/SHA256:fixture/)).toBeInTheDocument()
  expect(form.getByRole('status')).toHaveTextContent('Touch the security key.')
  press('Trust host key')
  expect(connection.send).toHaveBeenLastCalledWith({ type: 'answer', id: 'host', value: 'yes' })

  const fixtureInput = ' fixture passphrase '
  receive({ type: 'prompt', id: 'ask', kind: 'secret', text: 'Enter the passphrase for your SSH key' })
  const input = form.getByLabelText('SSH response')
  expect(input).toHaveAttribute('type', 'password')
  fireEvent.change(input, { target: { value: fixtureInput } })
  press('Continue')
  expect(connection.send).toHaveBeenLastCalledWith({ type: 'answer', id: 'ask', value: fixtureInput })

  receive({ type: 'review', id: 'review', name: 'my-vm', address: 'ssh://me@box:2222', file: '/test/.ssh/authorized_keys', line: 'restricted test key' })
  expect(form.getByText('restricted test key')).toBeInTheDocument()
  expect(connection.send).toHaveBeenCalledTimes(2)
  press('Install key and add server')
  expect(connection.send).toHaveBeenLastCalledWith({ type: 'approve', id: 'review', approve: true })
  receive({ type: 'added', key: 'kf3x9a', name: 'my-vm', address: 'ssh://me@box:2222' })
  expect(shell.refreshServers).toHaveBeenCalledOnce()
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('uses an SSH config alias and can cancel an enrollment using the hub’s own SSH setup', () => {
  show()
  const form = begin('box-alias', true)
  expect(api.openServerEnrollment).toHaveBeenCalledWith({ address: 'box-alias', use_own_ssh: true }, expect.any(Function))
  receive({ type: 'review', id: 'review', name: 'my-vm', address: 'box-alias', use_own_ssh: true })
  expect(form.queryByText(/authorized_keys/)).toBeNull()
  press('Cancel')
  expect(connection.close).toHaveBeenCalledOnce()
  expect(connection.send).not.toHaveBeenCalled()
})

it('keeps the address and shows an enrollment failure', () => {
  show()
  const form = begin('me@box')
  receive({ type: 'error', error: 'SSH authentication was refused' })
  expect(form.getByRole('alert')).toHaveTextContent('SSH authentication was refused')
  expect(form.getByLabelText('SSH address')).toHaveValue('me@box')
  expect(shell.refreshServers).not.toHaveBeenCalled()
})

it('does not expose prompt fields on an insecure page', () => {
  vi.stubGlobal('isSecureContext', false)
  show()
  const form = begin('me@box')
  receive({ type: 'prompt', id: 'ask', kind: 'secret', text: 'Password:' })
  expect(form.queryByLabelText('SSH response')).toBeNull()
  expect(form.getByRole('alert')).toHaveTextContent(/HTTPS/)
  expect(connection.close).toHaveBeenCalledOnce()
})

it('lists each server with its state, and why one is away', () => {
  show(vm, { ...vm, key: 'k2k2k2', name: 'attic', state: 'attention', problem: 'the key was refused', version: undefined })
  const [first, second] = within(screen.getByRole('region', { name: 'Connected servers' })).getAllByRole('listitem')
  expect(first).toHaveTextContent('my-vmConnectedme@box · SessionBay 1.2.0')
  expect(second).toHaveTextContent('Needs you')
  expect(second).toHaveTextContent('attic is not connected and needs you: the key was refused.')
  expect(within(first).queryByRole('button', { name: /again/ })).toBeNull()
  fireEvent.click(within(second).getByRole('button', { name: 'Try attic again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('k2k2k2')
})

it('explains changed SSH authorization without a CLI command', () => {
  show({ ...vm, state: 'attention', reason: 'line_changed', problem: 'Use sessionbay peers remove.' })
  expect(screen.getByText(/Restore its restricted entry/)).toBeInTheDocument()
  expect(screen.queryByText(/sessionbay peers remove/)).toBeNull()
})

it('says when the bell of a server is off', () => {
  show({ ...vm, alerts: false })
  expect(screen.getByText(/^Its bell is off/)).toBeInTheDocument()
})

it('shows which remote agent hooks are missing on a connected server', () => {
  show({ ...vm, missing_hooks: ['claude', 'codex'] })
  expect(screen.getByText(/Claude Code and Codex/)).toHaveTextContent('Settings → Hooks')
})

it('removes one only after a question, and says that it is done', async () => {
  api.removeServer.mockResolvedValue({ left: true })
  show(vm)
  press('Remove my-vm')
  expect(api.removeServer).not.toHaveBeenCalled()
  press('Remove')
  await waitFor(() => expect(shell.toast).toHaveBeenCalledWith({ title: 'my-vm was removed' }))
  expect(api.removeServer).toHaveBeenCalledWith('kf3x9a')
  expect(shell.refreshServers).toHaveBeenCalled()
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('says what is left to do when the other server could not be told', async () => {
  api.removeServer.mockRejectedValueOnce(new Error('no daemon')).mockResolvedValue({ left: false })
  show({ ...vm, state: 'offline' })
  press('Remove my-vm')
  press('Remove')
  expect(await screen.findByText(/no daemon/)).toBeInTheDocument()
  press('Remove')
  const dialog = await screen.findByRole('dialog', { name: 'my-vm was removed here' })
  expect(dialog).toHaveTextContent('authorized_keys')
  expect(within(dialog).queryByRole('button', { name: 'Remove' })).toBeNull()
})

it('speaks of no key and no line where the own SSH setup is used', () => {
  show({ ...vm, state: 'offline', own_ssh: true })
  press('Remove my-vm')
  const dialog = screen.getByRole('dialog')
  expect(dialog).toHaveTextContent('nothing was written there and nothing is left')
  expect(dialog).not.toHaveTextContent('authorized_keys')
})

it('leaves out how an older update ended, and says how the one from here did', async () => {
  const old = { from: '1.0.0', to: '1.1.0', phase: 'failed', error: 'disk full', started_at: '', running: false }
  const status = { current: '1.2.0', check: true, offer: { version: '1.3.0', notes: '' } }
  api.lookForUpdate.mockResolvedValue({ ...status, job: old })
  api.startUpdate.mockResolvedValue({ ...status, job: { ...old, to: '1.3.0' } })
  show({ ...vm, update: 'there' })
  press(/^Look for an update/)
  expect(await screen.findByText(/^Update my-vm to 1\.3\.0\?/)).toBeInTheDocument()
  expect(screen.queryByText(/disk full/)).toBeNull()
  press('Update my-vm')
  expect(await screen.findByText('SessionBay was not updated to 1.3.0: disk full')).toBeInTheDocument()
})

it('updates a server that is too old, after the user saw the version', async () => {
  const status = { current: '1.2.0', check: true }
  api.lookForUpdate.mockResolvedValue({ ...status, offer: { version: '1.3.0', notes: 'https://x.example' } })
  api.startUpdate.mockResolvedValue({ ...status, job: { from: '1.2.0', to: '1.3.0', phase: 'downloading', started_at: '', running: true } })
  show({ ...vm, update: 'there' })
  expect(screen.getByText('Look only')).toBeInTheDocument()
  expect(screen.getByText(/^SessionBay on my-vm \(1\.2\.0\) is too old for this one\. Update it there/)).toBeInTheDocument()
  press('Look for an update of my-vm…')
  expect(await screen.findByText(/^Update my-vm to 1\.3\.0\?/)).toBeInTheDocument()
  expect(api.startUpdate).not.toHaveBeenCalled()
  press('Update my-vm')
  expect(await screen.findByText(/^Downloading SessionBay 1\.3\.0/)).toBeInTheDocument()
  expect(api.startUpdate).toHaveBeenCalledWith('1.3.0', 'kf3x9a')
})

it('says why a server cannot be updated from here', async () => {
  api.lookForUpdate.mockRejectedValueOnce(new Error('this is a build from the source')).mockResolvedValueOnce({ current: '1', check: true }).mockResolvedValue({ current: '1', check: true, offer: { version: '2', notes: '' }, by_hand: 'no service' })
  show({ ...vm, update: 'there' })
  for (const said of [/build from the source/, /no newer release/, /cannot update itself there: no service/]) {
    press(/^Look for an update/)
    expect(await screen.findByText(said)).toBeInTheDocument()
  }
})

it('offers no update there when this SessionBay is the older one', () => {
  show({ ...vm, update: 'here' })
  expect(screen.getByText(/^This SessionBay is too old for the one on my-vm/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /update/i })).toBeNull()
})
