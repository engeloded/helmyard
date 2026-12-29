import { afterEach, beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { ServerStatus } from '../api/servers'
import { ServersPanel } from '../components/servers/ServersPanel'

const api = vi.hoisted(() => ({ enrollServer: vi.fn(), removeServer: vi.fn(), lookForUpdate: vi.fn(), startUpdate: vi.fn() }))
vi.mock('../api/client', () => api)
const shell = vi.hoisted(() => ({ servers: undefined as unknown, refreshServers: vi.fn(), retryServer: vi.fn(), toast: vi.fn() }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const vm: ServerStatus = { key: 'kf3x9a', name: 'my-vm', address: 'me@box', state: 'online', version: '1.2.0', alerts: true }
const show = (...servers: ServerStatus[]) => {
  shell.servers = servers
  render(<ServersPanel />)
}
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))

beforeEach(() => {
  vi.stubGlobal('isSecureContext', true)
  for (const mock of [...Object.values(api), shell.refreshServers, shell.retryServer, shell.toast]) mock.mockReset()
})
afterEach(() => vi.unstubAllGlobals())

const addForm = () => {
  press('Add server')
  return within(screen.getByRole('dialog', { name: 'Add server' }))
}

it('enrolls a server only after approval and refreshes the list', async () => {
  api.enrollServer.mockResolvedValue({ key: 'kf3x9a', name: 'my-vm', address: 'ssh://me@box:2222' })
  show()
  const form = addForm()
  expect(form.getByText(/authorized_keys/)).toBeInTheDocument()
  expect(form.getByLabelText(/SSH password/i)).toHaveValue('')
  fireEvent.change(form.getByLabelText('Host'), { target: { value: 'box' } })
  fireEvent.change(form.getByLabelText('SSH user'), { target: { value: 'me' } })
  fireEvent.change(form.getByLabelText(/port/i), { target: { value: '2222' } })
  fireEvent.change(form.getByLabelText(/display name/i), { target: { value: 'my-vm' } })
  expect(api.enrollServer).not.toHaveBeenCalled()
  press('Connect over SSH')
  await waitFor(() => expect(shell.refreshServers).toHaveBeenCalledOnce())
  expect(api.enrollServer).toHaveBeenCalledWith({ host: 'box', user: 'me', port: 2222, name: 'my-vm' })
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('submits the one-time password as entered and clears it even on error', async () => {
  const fixtureInput = ' fixture password '
  api.enrollServer.mockRejectedValue(new Error('SSH authentication was refused'))
  show()
  const form = addForm()
  const input = form.getByLabelText(/SSH password/i)
  expect(input).toHaveAttribute('type', 'password')
  fireEvent.change(form.getByLabelText('Host'), { target: { value: 'box' } })
  fireEvent.change(form.getByLabelText('SSH user'), { target: { value: 'me' } })
  fireEvent.change(input, { target: { value: fixtureInput } })
  press('Connect over SSH')
  expect(api.enrollServer).toHaveBeenCalledWith({ host: 'box', user: 'me', password: fixtureInput })
  expect(input).toHaveValue('')
  expect(await form.findByRole('alert')).toHaveTextContent('SSH authentication was refused')
})

it('offers keys only on an insecure page', () => {
  vi.stubGlobal('isSecureContext', false)
  show()
  const form = addForm()
  expect(form.queryByLabelText(/SSH password/i)).toBeNull()
  expect(form.getByText(/Open Helmyard over HTTPS/)).toBeInTheDocument()
})

it('keeps the address and shows the error when SSH is refused', async () => {
  api.enrollServer.mockRejectedValue(new Error('SSH authentication was refused'))
  show()
  const form = addForm()
  fireEvent.change(form.getByLabelText('Host'), { target: { value: 'box' } })
  fireEvent.change(form.getByLabelText('SSH user'), { target: { value: 'me' } })
  press('Connect over SSH')
  expect(await form.findByRole('alert')).toHaveTextContent('SSH authentication was refused')
  expect(form.getByLabelText('Host')).toHaveValue('box')
  expect(shell.refreshServers).not.toHaveBeenCalled()
  press('Cancel')
  expect(screen.queryByRole('dialog')).toBeNull()
})

it('lists each server with its state, and why one is away', () => {
  show(vm, { ...vm, key: 'k2k2k2', name: 'attic', state: 'attention', problem: 'the key was refused', version: undefined })
  const [first, second] = within(screen.getByRole('region', { name: 'Connected servers' })).getAllByRole('listitem')
  expect(first).toHaveTextContent('my-vmConnectedme@box · Helmyard 1.2.0')
  expect(second).toHaveTextContent('Needs you')
  expect(second).toHaveTextContent('attic is not connected and needs you: the key was refused.')
  expect(within(first).queryByRole('button', { name: /again/ })).toBeNull()
  fireEvent.click(within(second).getByRole('button', { name: 'Try attic again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('k2k2k2')
})

it('explains changed SSH authorization without a CLI command', () => {
  show({ ...vm, state: 'attention', reason: 'line_changed', problem: 'Use helmyard peers remove.' })
  expect(screen.getByText(/Restore its restricted entry/)).toBeInTheDocument()
  expect(screen.queryByText(/helmyard peers remove/)).toBeNull()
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
  expect(await screen.findByText('Helmyard was not updated to 1.3.0: disk full')).toBeInTheDocument()
})

it('updates a server that is too old, after the user saw the version', async () => {
  const status = { current: '1.2.0', check: true }
  api.lookForUpdate.mockResolvedValue({ ...status, offer: { version: '1.3.0', notes: 'https://x.example' } })
  api.startUpdate.mockResolvedValue({ ...status, job: { from: '1.2.0', to: '1.3.0', phase: 'downloading', started_at: '', running: true } })
  show({ ...vm, update: 'there' })
  expect(screen.getByText('Look only')).toBeInTheDocument()
  expect(screen.getByText(/^Helmyard on my-vm \(1\.2\.0\) is too old for this one\. Update it there/)).toBeInTheDocument()
  press('Look for an update of my-vm…')
  expect(await screen.findByText(/^Update my-vm to 1\.3\.0\?/)).toBeInTheDocument()
  expect(api.startUpdate).not.toHaveBeenCalled()
  press('Update my-vm')
  expect(await screen.findByText(/^Downloading Helmyard 1\.3\.0/)).toBeInTheDocument()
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

it('offers no update there when this Helmyard is the older one', () => {
  show({ ...vm, update: 'here' })
  expect(screen.getByText(/^This Helmyard is too old for the one on my-vm/)).toBeInTheDocument()
  expect(screen.queryByRole('button', { name: /update/i })).toBeNull()
})
