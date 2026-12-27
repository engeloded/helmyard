import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { KillDialog } from '../components/KillDialog'
import { make } from './sessionFixture'

const killSessionMock = vi.fn()
vi.mock('../api/client', () => ({
  killSession: (...args: unknown[]) => killSessionMock(...args),
}))

const running = make()

describe('KillDialog', () => {
  it('reports an accepted unresolved kill as pending rather than killed', async () => {
    killSessionMock.mockResolvedValueOnce({
      session: { ...running, state: 'stopping' }, outcome: 'accepted-pending',
    })
    const onToast = vi.fn()
    render(<KillDialog session={running} open onClose={vi.fn()} onToast={onToast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Kill' }))
    await waitFor(() => expect(onToast).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Termination pending', variant: 'warning',
    })))
    expect(onToast).not.toHaveBeenCalledWith(expect.objectContaining({ title: 'Session killed' }))
  })

  it('stays open and says why the kill failed', async () => {
    killSessionMock.mockRejectedValueOnce(new Error('daemon is restarting'))
    const onClose = vi.fn()
    render(<KillDialog session={running} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Kill' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Kill failed: daemon is restarting')
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('ignores Escape while the kill runs, so that its failure is seen', async () => {
    let refuse = (_: Error) => {}
    killSessionMock.mockReturnValueOnce(new Promise((_, reject) => { refuse = reject }))
    const onClose = vi.fn()
    render(<KillDialog session={running} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Kill' }))
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
    refuse(new Error('refused'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Kill failed: refused')
  })
})
