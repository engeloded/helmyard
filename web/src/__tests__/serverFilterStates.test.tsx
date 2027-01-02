import { render, screen } from '@testing-library/react'
import { afterEach, expect, it, vi } from 'vitest'
import { ServerFilter } from '../components/home/ServerFilter'
import { make, snapshotOf, waitOf } from './homeWorld'

const snapshot = snapshotOf([make({ id: 'a' }), make({ id: 'b' }), make({ id: 'c' })], {
  needs_you: [waitOf({ key: '1', ledger_id: 'a' }), waitOf({ key: '2', ledger_id: 'b', asks: 'message' }), waitOf({ key: '3', ledger_id: 'c', asks: 'message' })],
})
let state = 'online'
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot, selfName: 'laptop', servers: [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state }] }) }))

it('counts a question as waiting at the server filter, and a finished turn not', () => {
  render(<ServerFilter only={null} onOnly={() => {}} />)
  expect(screen.getByRole('button', { name: 'laptop 1 waiting' })).toBeInTheDocument()
})

afterEach(() => {
  state = 'online'
})

it('says why a server is away only where that server is the chosen one', () => {
  state = 'offline'
  const line = () => screen.queryByRole('region', { name: 'Servers that are away' })
  const { rerender } = render(<ServerFilter only={null} onOnly={() => {}} />)
  expect(line()).toBeNull()
  expect(screen.getByRole('img', { name: 'offline' })).toBeInTheDocument()
  rerender(<ServerFilter only="" onOnly={() => {}} />)
  expect(line()).toBeNull()
  rerender(<ServerFilter only="kf3x9a" onOnly={() => {}} />)
  expect(line()).toHaveTextContent('my-vm is offline')
  expect(screen.getByRole('button', { name: 'Try my-vm again' })).toBeInTheDocument()
})
