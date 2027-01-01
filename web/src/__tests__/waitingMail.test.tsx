import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, renderHook, screen, waitFor } from '@testing-library/react'
import type { SessionMessage } from '../api/types'
import { ChatRow } from '../components/chat/ChatRow'
import { WaitingMail, useWaitingMail } from '../components/WaitingMail'

const api = vi.hoisted(() => ({ getMessage: vi.fn(), cancelMessage: vi.fn(), listMessages: vi.fn(), getChatEntry: vi.fn() }))
vi.mock('@/api/client', () => api)
afterEach(() => vi.resetAllMocks())

const message = (more: Partial<SessionMessage> = {}): SessionMessage => ({
  id: 'm1', kind: 'message', to: 's1', from: 's2', from_name: 'Planner', state: 'waiting', says: 'waiting: a turn runs',
  created_at: '2026-01-01T12:00:00Z', expires_at: '2026-01-02T12:00:00Z', ...more,
})

describe('messages that wait for a session', () => {
  it('shows nothing when none does', () => {
    render(<WaitingMail messages={[]} />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('says who sent each, why it waits and, on request, its text', async () => {
    api.getMessage.mockResolvedValue(message({ text: 'please look' }))
    render(<WaitingMail messages={[message(), message({ id: 'm2', from: undefined, from_name: undefined }), message({ id: 'm3', kind: 'notice', from: undefined, from_name: 'SessionBay' })]} />)
    fireEvent.click(screen.getByRole('button', { name: '3 messages wait' }))
    const rows = await screen.findAllByRole('listitem')
    expect(rows.map((row) => row.querySelector('span')?.textContent)).toEqual(['From Planner', 'From a program', 'From SessionBay'])
    expect(rows[0]).toHaveTextContent('waiting: a turn runs')
    fireEvent.click(screen.getAllByRole('button', { name: 'Show text' })[0])
    expect(await screen.findByText('please look')).toBeInTheDocument()
    expect(api.getMessage).toHaveBeenCalledWith('m1')
  })

  it('cancels one, and says when it is too late', async () => {
    api.cancelMessage.mockRejectedValueOnce(new Error('it is being typed')).mockResolvedValueOnce(message({ state: 'cancelled' }))
    render(<WaitingMail messages={[message()]} />)
    fireEvent.click(screen.getByRole('button', { name: '1 message waits' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Cancel message' }))
    expect(await screen.findByRole('alert')).toHaveTextContent('it is being typed')
    await act(async () => void fireEvent.click(screen.getByRole('button', { name: 'Cancel message' })))
    expect(screen.getByRole('button', { name: 'Cancelled' })).toBeDisabled()
  })

  it('asks for those of a session that is not live', async () => {
    api.listMessages.mockResolvedValue([message(), message({ id: 'm2', to: 's2' }), message({ id: 'm3', state: 'expired' })])
    const { result } = renderHook(() => useWaitingMail('s1', undefined, true))
    await waitFor(() => expect(result.current.map((m) => m.id)).toEqual(['m1']))
  })
})

it("Chat does not show another session's message as the user's own", () => {
  const { container } = render(<ChatRow entry={{ id: '1.0', kind: 'user', text: 'please look', from: 'Planner' }} conversation="c" />)
  expect(screen.getByText('Message from Planner')).toBeInTheDocument()
  expect(container.querySelector('[data-user-message]')).toBeNull()
  expect(screen.queryByText('You:')).toBeNull()
})
