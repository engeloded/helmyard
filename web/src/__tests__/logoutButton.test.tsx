import { describe, it, expect, vi } from 'vitest'
import { render, screen, fireEvent, waitFor } from '@testing-library/react'
import { LogoutButton } from '../components/LogoutButton'
import { outboxOf } from '../components/chat/chatOutbox'
import { changeDraft, getDraft, lineLost, lineSent } from '../components/advanced/commandDraft'

const logOut = vi.fn()
const navigate = vi.fn()
const toast = vi.fn()

vi.mock('../api/client', async (original) => ({ ...(await original<object>()), logOut: () => logOut() }))
vi.mock('@tanstack/react-router', () => ({ useRouter: () => ({ navigate }) }))

describe('LogoutButton', () => {
  it('logs this browser out and shows the login page', async () => {
    logOut.mockResolvedValue(undefined)
    render(<LogoutButton toast={toast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith({ to: '/login', replace: true }))
  })

  it('forgets what was typed for the terminals, also what an earlier page left', async () => {
    logOut.mockResolvedValue(undefined)
    navigate.mockReset()
    sessionStorage.setItem('sessionbay-command-draft:old', JSON.stringify({ text: 'old', sending: [], returned: false }))
    sessionStorage.setItem('sessionbay.kept-typed', JSON.stringify([{ label: 'A-1, comment', text: 'secret' }]))
    sessionStorage.setItem('another', 'kept')
    changeDraft('s1', (draft) => lineSent(draft, 7, 'secret'))
    render(<LogoutButton toast={toast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }))
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    // The answer to a sent line comes too late to bring it back.
    changeDraft('s1', (draft) => lineLost(draft, 7))
    expect([getDraft('s1').text, getDraft('old').text]).toEqual(['', ''])
    expect(Object.keys(sessionStorage)).toEqual(['another'])
  })

  it('forgets what was written in Chat, also what an earlier page left', async () => {
    logOut.mockResolvedValue(undefined)
    navigate.mockReset()
    localStorage.setItem('sessionbay-chat-draft:old', JSON.stringify({ text: 'old', photos: [] }))
    localStorage.setItem('another', 'kept')
    const box = outboxOf('s1')
    box.write('secret')
    render(<LogoutButton toast={toast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }))
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    box.write('too late')
    expect([box.get().text, outboxOf('s1').get().text, outboxOf('old').get().text]).toEqual(['', '', ''])
    expect(Object.keys(localStorage)).toEqual(['another'])
    localStorage.clear()
  })

  it('stays, and says why, when the daemon does not answer', async () => {
    navigate.mockReset()
    logOut.mockRejectedValue(new Error('no answer'))
    changeDraft('s1', (draft) => ({ ...draft, text: 'kept' }))
    render(<LogoutButton toast={toast} />)
    fireEvent.click(screen.getByRole('button', { name: 'Log out' }))
    await waitFor(() => expect(toast).toHaveBeenCalledWith({ title: 'Log out failed', description: 'no answer', variant: 'destructive' }))
    expect(navigate).not.toHaveBeenCalled()
    expect(getDraft('s1').text).toBe('kept')
  })
})
