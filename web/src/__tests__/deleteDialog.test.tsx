import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DeleteDialog } from '../components/DeleteDialog'
import { APIError } from '../api/types'
import { make } from './sessionFixture'

const deleteSessionMock = vi.fn()
vi.mock('../api/client', () => ({
  deleteSession: (...args: unknown[]) => deleteSessionMock(...args),
}))

const dead = make({ state: 'dead' })

describe('DeleteDialog', () => {
  it('refreshes on a structured stopping conflict instead of leaving stale delete controls', async () => {
    deleteSessionMock.mockRejectedValueOnce(new APIError('termination pending', 409, {
      reason: 'not_dead', state: 'stopping'
    }))
    const onToast = vi.fn()
    const onSuccess = vi.fn()
    const onConflict = vi.fn()
    const onClose = vi.fn()
    render(<DeleteDialog session={dead} open onClose={onClose} onToast={onToast} onSuccess={onSuccess} onConflict={onConflict} />)
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(onToast).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Termination pending', variant: 'warning',
    })))
    expect(onConflict).toHaveBeenCalledTimes(1)
    expect(onSuccess).not.toHaveBeenCalled()
    expect(onClose).toHaveBeenCalledTimes(1)
  })

  it('stays open and says why any other delete failed', async () => {
    deleteSessionMock.mockRejectedValueOnce(new Error('daemon is restarting'))
    const onClose = vi.fn()
    render(<DeleteDialog session={dead} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Delete' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Delete failed: daemon is restarting')
    expect(onClose).not.toHaveBeenCalled()
  })
})
