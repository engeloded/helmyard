import { beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ServerStatus } from '../api/servers'
import { ServersAway } from '../components/ServersAway'

const shell = vi.hoisted(() => ({ servers: undefined as unknown, retryServer: vi.fn() }))
vi.mock('../routes/shellContext', () => ({ useShell: () => shell }))
beforeEach(() => shell.retryServer.mockReset())

const vm: ServerStatus = { key: 'a', name: 'my-vm', address: 'box', state: 'online' }
const show = (...servers: ServerStatus[]) => {
  shell.servers = servers
  return <ServersAway />
}
const line = () => screen.queryByRole('region', { name: 'Servers that are away' })

it('is nothing while all are there, or connect for the first time', () => {
  const { rerender } = render(show(vm))
  expect(line()).toBeNull()
  rerender(show({ ...vm, state: 'connecting' }))
  expect(line()).toBeNull()
  shell.servers = undefined
  rerender(<ServersAway />)
  expect(line()).toBeNull()
})

it('says why one is away, tries again, and stays until that has ended', () => {
  const { rerender } = render(show({ ...vm, state: 'offline', problem: 'it does not answer' }))
  expect(line()).toHaveTextContent('my-vm is offline: it does not answer.')
  fireEvent.click(screen.getByRole('button', { name: 'Try my-vm again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('a')
  rerender(show({ ...vm, state: 'connecting' }))
  expect(screen.getByRole('button', { name: 'Try my-vm again' })).toHaveTextContent('Trying…')
  rerender(show(vm))
  expect(line()).toBeNull()
})

it('has one line for several, and unfolds them', () => {
  render(show({ ...vm, state: 'offline' }, { ...vm, key: 'b', name: 'attic', state: 'attention', problem: 'the key was refused' }, { ...vm, key: 'c', name: 'shed' }))
  expect(line()).toHaveTextContent(/^2 servers are away: my-vm, attic$/)
  fireEvent.click(screen.getByRole('button', { expanded: false }))
  expect(line()).toHaveTextContent('attic is not connected and needs you: the key was refused.')
  fireEvent.click(screen.getByRole('button', { name: 'Try attic again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('b')
})
