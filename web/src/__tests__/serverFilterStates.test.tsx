import { render, screen } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { ServerFilter } from '../components/home/ServerFilter'
import { make, snapshotOf, waitOf } from './homeWorld'

const snapshot = snapshotOf([make({ id: 'a' }), make({ id: 'b' }), make({ id: 'c' })], {
  needs_you: [waitOf({ key: '1', ledger_id: 'a' }), waitOf({ key: '2', ledger_id: 'b', asks: 'message' }), waitOf({ key: '3', ledger_id: 'c', asks: 'message' })],
})
vi.mock('../routes/shellContext', () => ({ useShell: () => ({ snapshot, selfName: 'laptop', servers: [{ key: 'kf3x9a', name: 'my-vm', address: 'box', state: 'online' }] }) }))

it('counts a question as waiting at the server filter, and a finished turn not', () => {
  render(<ServerFilter only={null} onOnly={() => {}} />)
  expect(screen.getByRole('button', { name: 'laptop 1 waiting' })).toBeInTheDocument()
})
