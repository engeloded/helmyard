import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ResumeDialog } from '../components/ResumeDialog'
import { make } from './sessionFixture'

const resumeSessionMock = vi.fn()
vi.mock('../api/client', () => ({
  resumeSession: (...args: unknown[]) => resumeSessionMock(...args),
}))

const dead = make({ state: 'dead', resumable: true })

describe('ResumeDialog', () => {
  it('stays open with the reason when the daemon refuses, and clears it on the next try', async () => {
    resumeSessionMock.mockRejectedValueOnce(new Error('its conversation is open elsewhere'))
    const onClose = vi.fn()
    render(<ResumeDialog session={dead} open onClose={onClose} onToast={vi.fn()} />)
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('Resume failed: its conversation is open elsewhere')
    expect(onClose).not.toHaveBeenCalled()

    resumeSessionMock.mockResolvedValueOnce({ attach_command: 'tmux attach' })
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
    // It goes away: the command to attach is behind Attach.
    await waitFor(() => expect(onClose).toHaveBeenCalled())
  })

  it('says after a resume that it worked, without the command of tmux', async () => {
    resumeSessionMock.mockResolvedValueOnce({ attach_command: 'tmux attach' })
    const onToast = vi.fn()
    render(<ResumeDialog session={dead} open onClose={vi.fn()} onToast={onToast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Resume' }))
    await waitFor(() => expect(onToast).toHaveBeenCalledWith({ title: 'Session resumed' }))
    expect(screen.queryByText('tmux attach')).toBeNull()
  })
})
