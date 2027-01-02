import { beforeEach, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ServerStatus } from '../api/servers'
import { ServersAway, ServersAwayOver } from '../components/ServersAway'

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
  rerender(show({ ...vm, state: 'connecting', problem: 'it does not answer' }))
  expect(line()).toHaveTextContent('Connecting to my-vm… Before: it does not answer.')
  expect(screen.getByRole('button', { name: 'Try my-vm again' })).toHaveTextContent('Trying…')
  rerender(show(vm))
  expect(line()).toBeNull()
})

it('says it on a page that is opened while one that was there before is tried again', () => {
  render(show({ ...vm, state: 'connecting', seen_at: '2026-06-27T10:00:00Z' }))
  expect(line()).toHaveTextContent('Connecting to my-vm…')
})

const away = (key: string, problem: string): ServerStatus => ({ ...vm, key, name: key, state: 'attention', problem })

it('says why for two, and folds more into one line', () => {
  const { rerender } = render(show(away('attic', 'the key was refused'), away('shed', 'it does not answer'), { ...vm, key: 'c' }))
  expect(line()).toHaveTextContent(/the key was refused.*it does not answer/)
  rerender(show(away('attic', 'the key was refused'), away('shed', 'it does not answer'), away('barn', 'it does not answer')))
  expect(line()).toHaveTextContent('3 servers are away: attic, shed, barn')
  expect(line()).not.toHaveTextContent('refused')
  fireEvent.click(screen.getByRole('button', { name: /^3 servers are away/ }))
  fireEvent.click(screen.getByRole('button', { name: 'Try attic again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('attic')
})

it('tells a screen reader once, in a place that was there before', () => {
  const { rerender } = render(show(vm))
  const live = screen.getByRole('status')
  expect(live).toBeEmptyDOMElement()
  rerender(show(away('attic', 'the key was refused')))
  expect(live).toHaveTextContent('Cannot be reached: attic')
})

it('says nothing to a screen reader before the first attempt has failed', () => {
  render(show({ ...vm, state: 'connecting', seen_at: '2026-06-27T10:00:00Z' }))
  expect(screen.getByRole('status')).toBeEmptyDOMElement()
})

it('over a terminal has the server of that one in full, and another as a word until a click', () => {
  shell.servers = [away('attic', 'the key was refused')]
  const { rerender } = render(<ServersAwayOver of="attic" />)
  expect(line()).toHaveTextContent('the key was refused')
  rerender(<ServersAwayOver of="" />)
  expect(line()).not.toHaveTextContent('refused')
  fireEvent.click(screen.getByRole('button', { name: 'attic is away' }))
  expect(line()).toHaveTextContent('the key was refused')
  fireEvent.click(screen.getByRole('button', { name: 'Try attic again' }))
  expect(shell.retryServer).toHaveBeenCalledWith('attic')
})
