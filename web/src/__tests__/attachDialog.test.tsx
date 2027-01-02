import { describe, it, expect, vi, beforeEach } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { AttachDialog } from '../components/AttachDialog'
import type { Session } from '../api/types'
import { make } from './sessionFixture'

// AttachDialog renders the daemon's attach command for a running session. Rows with an
// empty tmux_session render a neutral not-attachable note and never copy a
// command.

const toastMock = vi.fn()

const makeSession = (more: Partial<Session> = {}): Session =>
  make({ attach_command: "tmux -S '/run/user/1000/sessionbay/tmux.sock' attach -t 'sessionbay-s1'", ...more })

describe('AttachDialog', () => {
  beforeEach(() => {
    toastMock.mockReset()
  })

  it('shows the tmux attach command for a launched session', () => {
    render(<AttachDialog session={makeSession()} open onClose={() => {}} onToast={toastMock} />)
    expect(screen.getByText('tmux -S \'/run/user/1000/sessionbay/tmux.sock\' attach -t \'sessionbay-s1\'')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Copy/ })).toBeInTheDocument()
  })

  it('shows the tmux attach command for a session with another tmux name', () => {
    render(
      <AttachDialog
        session={makeSession({ tmux_session: 'user-plain-terminal', attach_command: "tmux attach -t 'user-plain-terminal'", session_id: '' })}
        open
        onClose={() => {}}
        onToast={toastMock}
      />,
    )
    expect(screen.getByText("tmux attach -t 'user-plain-terminal'")).toBeInTheDocument()
    expect(screen.getByRole('button', { name: /Copy/ })).toBeInTheDocument()
  })

  it('shell-quotes tmux names before rendering or copying the command', async () => {
    const writeText = vi.fn()
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: { writeText },
    })

    render(
      <AttachDialog
        session={makeSession({
          attach_command: "tmux attach -t 'user term'\\''; touch /tmp/pwn #'",
          tmux_session: "user term'; touch /tmp/pwn #",
          session_id: '',
        })}
        open
        onClose={() => {}}
        onToast={toastMock}
      />,
    )

    const quotedCommand = "tmux attach -t 'user term'\\''; touch /tmp/pwn #'"
    expect(screen.getByText(quotedCommand)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: /Copy/ }))
    expect(writeText).toHaveBeenCalledWith(quotedCommand)
    await waitFor(() => expect(toastMock).toHaveBeenCalledWith({ title: 'Copied to clipboard' }))
  })

  it('does not claim a copy that the browser refused', async () => {
    const writeText = vi.fn().mockRejectedValue(new Error('denied'))
    Object.defineProperty(navigator, 'clipboard', { configurable: true, value: { writeText } })
    render(<AttachDialog session={makeSession()} open onClose={() => {}} onToast={toastMock} />)
    fireEvent.click(screen.getByRole('button', { name: /Copy/ }))
    await waitFor(() => expect(toastMock).toHaveBeenCalledWith(expect.objectContaining({ title: 'Could not copy' })))
    expect(toastMock).toHaveBeenCalledTimes(1)
  })

  it('does not render a copy command for a dead row with a stale tmux name', () => {
    render(
      <AttachDialog
        session={makeSession({
          attach_command: "tmux attach -t 'stale-user-terminal'",
          tmux_session: 'stale-user-terminal',
          state: 'dead',
        })}
        open
        onClose={() => {}}
        onToast={toastMock}
      />,
    )
    expect(screen.getByText(/No attachable tmux session/i)).toBeInTheDocument()
    expect(screen.queryByText("tmux attach -t 'stale-user-terminal'")).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Copy/ })).not.toBeInTheDocument()
  })

  it('renders a no-target note (and NO empty tmux command / Copy) for a row without tmux_session', () => {
    render(
      <AttachDialog
        session={makeSession({ tmux_session: '' })}
        open
        onClose={() => {}}
        onToast={toastMock}
      />,
    )
    expect(screen.getByText(/No attachable tmux session/i)).toBeInTheDocument()
    expect(screen.getByText(/session is not running/i)).toBeInTheDocument()
    // The empty-target command must never render.
    expect(screen.queryByText('tmux attach -t')).not.toBeInTheDocument()
    expect(screen.queryByText(/tmux attach -t\s*$/)).not.toBeInTheDocument()
    // No Copy affordance (nothing to copy).
    expect(screen.queryByRole('button', { name: /Copy/ })).not.toBeInTheDocument()
  })

  it('renders the same no-target note for a second row with an empty tmux_session', () => {
    render(
      <AttachDialog
        session={makeSession({ tmux_session: '', state: 'pending' })}
        open
        onClose={() => {}}
        onToast={toastMock}
      />,
    )
    expect(screen.getByText(/No attachable tmux session/i)).toBeInTheDocument()
    expect(screen.getByText(/session is not running/i)).toBeInTheDocument()
    // Still no empty-target command and no Copy.
    expect(screen.queryByText('tmux attach -t')).not.toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Copy/ })).not.toBeInTheDocument()
  })
})
