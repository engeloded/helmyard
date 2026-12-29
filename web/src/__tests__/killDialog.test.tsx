import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { EndSessionDialog } from '../components/EndSessionDialog'
import { make } from './sessionFixture'

const killSessionMock = vi.fn()
vi.mock('../api/client', () => ({
  killSession: (...args: unknown[]) => killSessionMock(...args),
}))

const running = make()

describe('EndSessionDialog', () => {
  it('reports an accepted unresolved kill as pending rather than killed', async () => {
    killSessionMock.mockResolvedValueOnce({
      session: { ...running, state: 'stopping' }, outcome: 'accepted-pending',
    })
    const onToast = vi.fn()
    render(<EndSessionDialog session={running} open onClose={vi.fn()} onToast={onToast} />)
    fireEvent.click(screen.getByRole('button', { name: 'End session' }))
    await waitFor(() => expect(onToast).toHaveBeenCalledWith(expect.objectContaining({
      title: 'Session is stopping', variant: 'warning',
    })))
    expect(onToast).not.toHaveBeenCalledWith(expect.objectContaining({ title: 'Session ended' }))
  })

  it('stays open and says why the kill failed', async () => {
    killSessionMock.mockRejectedValueOnce(new Error('daemon is restarting'))
    const onClose = vi.fn()
    render(<EndSessionDialog session={running} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'End session' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not end session: daemon is restarting')
    expect(onClose).not.toHaveBeenCalled()
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('ignores Escape while the kill runs, so that its failure is seen', async () => {
    let refuse = (_: Error) => {}
    killSessionMock.mockReturnValueOnce(new Promise((_, reject) => { refuse = reject }))
    const onClose = vi.fn()
    render(<EndSessionDialog session={running} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'End session' }))
    fireEvent.keyDown(screen.getByRole('dialog'), { key: 'Escape' })
    expect(onClose).not.toHaveBeenCalled()
    refuse(new Error('refused'))
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not end session: refused')
  })
})
