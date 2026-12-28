import { beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import type { ServerStatus } from '../api/servers'
import { peerName } from '../components/servers/AddServer'
import { ServersPanel } from '../components/servers/ServersPanel'

const api = vi.hoisted(() => ({ removeServer: vi.fn(), lookForUpdate: vi.fn(), startUpdate: vi.fn() }))
vi.mock('../api/client', () => api)
const shell = vi.hoisted(() => ({ servers: undefined as unknown, selfName: 'laptop', retryServer: vi.fn(), toast: vi.fn() }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))

const vm: ServerStatus = { key: 'kf3x9a', name: 'my-vm', address: 'me@box', state: 'online', version: '1.2.0', alerts: true }
const show = (...servers: ServerStatus[]) => {
  shell.servers = servers
  render(<ServersPanel />)
}
const press = (name: string | RegExp) => fireEvent.click(screen.getByRole('button', { name }))

beforeEach(() => [...Object.values(api), shell.retryServer, shell.toast].forEach((mock) => mock.mockReset()))

const howTo = () => screen.getByRole('button', { name: 'How to add a server' })

it.each([['without a server', []], ['with one', [vm]]] as const)('%s, keeps closed how to add one, until a click opens it and the next closes it', (_, servers) => {
  show(...servers)
  expect(howTo()).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText(/helmyard servers add/)).toBeNull()
  expect(screen.queryByText(/authorized_keys/)).toBeNull()
  fireEvent.click(howTo())
  expect(howTo()).toHaveAttribute('aria-expanded', 'true')
  expect(document.getElementById(howTo().getAttribute('aria-controls')!)).toHaveTextContent('helmyard servers add user@host')
  fireEvent.click(howTo())
  expect(howTo()).toHaveAttribute('aria-expanded', 'false')
  expect(screen.queryByText(/helmyard servers add/)).toBeNull()
})

it('says what adding one writes there and allows, and names no machine', () => {
  shell.servers = []
  const { container } = render(<ServersPanel />)
  expect(container).toHaveTextContent('No servers yet.')
  fireEvent.click(howTo())
  expect(screen.getByText('restrict,command="…/helmyard bridge --peer ID" ssh-ed25519 KEY helmyard-peer ID NAME')).toBeInTheDocument()
  expect(screen.getByText('so they can run programs there as you')).toBeInTheDocument()
  expect(container).toHaveTextContent('By itself it opens no shell, no terminal and no port forwarding.')
  expect(container).toHaveTextContent('Nothing changes there before you answer “y”.')
  expect(container).toHaveTextContent('The text of those sessions passes through this computer.')
  expect(container).toHaveTextContent('The private key is made for this connection only and stays on this computer.')
  expect(container).toHaveTextContent('helmyard peers remove NAME')
  expect(container).toHaveTextContent('With --use-my-ssh nothing is written there')
  expect(container).not.toHaveTextContent(/laptop|my-vm/)
})

it('copies the command', async () => {
  const writeText = vi.fn().mockResolvedValue(undefined)
  vi.stubGlobal('navigator', { ...navigator, clipboard: { writeText } })
  show()
  fireEvent.click(howTo())
  press('Copy the command')
  await waitFor(() => expect(shell.toast).toHaveBeenCalled())
  expect(writeText).toHaveBeenCalledWith('helmyard servers add user@host')
  vi.unstubAllGlobals()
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

it('says when the bell of a server is off', () => {
  show({ ...vm, alerts: false })
  expect(screen.getByText(/^Its bell is off/)).toBeInTheDocument()
})

it('removes one only after a question, and says that it is done', async () => {
  api.removeServer.mockResolvedValue({ left: true })
  show(vm)
  press('Remove my-vm')
  expect(api.removeServer).not.toHaveBeenCalled()
  press('Remove')
  await waitFor(() => expect(shell.toast).toHaveBeenCalledWith({ title: 'my-vm was removed' }))
  expect(api.removeServer).toHaveBeenCalledWith('kf3x9a')
  expect(shell.retryServer).toHaveBeenCalled()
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
  expect(dialog).toHaveTextContent('run on my-vm: helmyard peers remove laptop')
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

it('calls this server what the command line calls it', () => {
  expect([peerName('My Laptop!'), peerName('é'), peerName('')]).toEqual(['My-Laptop', 'helmyard', 'helmyard'])
})
