import { act, cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { ChatModes } from '@/components/chat/ChatModes'
import { currentSetup } from '@/components/chat/chatSetup'
import { asksLess, modeShown, shownAs } from '@/lib/permissionModes'

const api = vi.hoisted(() => ({ getChatModes: vi.fn(), chooseChatMode: vi.fn() }))
vi.mock('@/api/client', () => api)

const Item = ({ checked, disabled, onChoose, children }: { checked: boolean; disabled: boolean; onChoose: () => void; children: ReactNode }) => (
  <button type="button" role="radio" aria-checked={checked} disabled={disabled} onClick={onChoose}>{children}</button>
)

describe('the permission modes of a session', () => {
  const onNotice = vi.fn()
  const onDone = vi.fn()
  const onChanged = vi.fn()
  const show = async (shown: string | undefined, blocked = false) => {
    render(<ChatModes sessionId="s" shown={shown} Item={Item} blocked={blocked} refusal={(r) => `refused: ${r}`} onNotice={onNotice} onChanged={onChanged} onDone={onDone} />)
    await act(async () => {})
  }
  const option = (name: string) => screen.getByRole('radio', { name })
  const click = (name: string) => act(async () => void fireEvent.click(option(name)))

  beforeEach(() => {
    Object.values(api).forEach((f) => f.mockReset())
    onNotice.mockReset()
    onDone.mockReset()
    onChanged.mockReset()
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'plan', 'accept_edits', 'auto'], began: 'ask', now: '', harness: 'claude' })
    api.chooseChatMode.mockResolvedValue({ outcome: 'changed', mode: 'auto' })
  })
  afterEach(cleanup)

  it('shows the one that counts, and asks before one that asks less', async () => {
    await show('manual mode')
    expect(option('Manual')).toBeChecked()
    expect(screen.queryByRole('radio', { name: 'Bypass permissions' })).toBeNull()
    expect(screen.getByText(/only there when a session is started with it/)).toBeInTheDocument()
    await click('Auto')
    expect(api.chooseChatMode).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent(/asks you less.*without asking you/)
    await click('Cancel')
    expect(option('Manual')).toBeChecked()
    await click('Auto')
    await click('Switch to Auto')
    expect(api.chooseChatMode).toHaveBeenCalledExactlyOnceWith('s', 'auto', true)
    expect(onNotice).toHaveBeenLastCalledWith({ text: 'Auto, until the agent is started again.', calm: true })
    expect(onDone).toHaveBeenCalledOnce()
  })

  it('asks nothing before one that asks more', async () => {
    api.chooseChatMode.mockResolvedValue({ outcome: 'changed', mode: 'plan' })
    await show('auto mode')
    await click('Plan')
    expect(api.chooseChatMode).toHaveBeenCalledExactlyOnceWith('s', 'plan', false)
  })

  it('has the names of Codex, and what it began with while nothing else is known', async () => {
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'accept_edits', 'auto', 'yolo'], began: 'auto', now: '', harness: 'codex' })
    await show(undefined)
    expect(option('Approve for me')).toBeChecked()
    await click('Full access')
    expect(screen.getByRole('alert')).toHaveTextContent(/any file on this computer/)
  })

  it('goes by what the screen of a session tells that has no conversation yet', async () => {
    api.getChatModes.mockResolvedValue({ modes: ['ask', 'auto'], began: 'auto', now: 'ask', harness: 'claude' })
    await show(undefined)
    expect(option('Manual')).toBeChecked()
  })

  it('has the user confirm when the agent turns out to ask more than the page knew', async () => {
    api.chooseChatMode.mockResolvedValueOnce({ outcome: 'unsure', mode: 'ask' })
    await show('auto mode')
    await click('Accept edits')
    expect(screen.getByRole('alert')).toHaveTextContent(/Accept edits asks you less/)
    await click('Cancel')
    expect(option('Manual')).toBeChecked()
  })

  it.each([
    [{ outcome: 'missing', mode: 'ask' }, /does not offer Auto in this session. The agent now has Manual/],
    [{ outcome: 'unconfirmed', mode: 'accept_edits' }, /did not confirm Auto. The agent now has Accept edits/],
    [{ outcome: 'unconfirmed' }, /Look in Terminal/],
    [{ outcome: 'open' }, /may still be open/],
    [{ outcome: 'kept' }, /nothing was changed/],
    [{ outcome: 'refused', reason: 'busy' }, /refused: busy/],
  ])('says what became of it: %o', async (result, says) => {
    api.chooseChatMode.mockResolvedValue(result)
    await show('manual mode')
    await click('Auto')
    await click('Switch to Auto')
    expect(screen.getByRole('status')).toHaveTextContent(says)
    expect(onDone).not.toHaveBeenCalled()
  })

  it('warns strongly when the agent was left in one that asks less than both, also when it is closed', async () => {
    api.chooseChatMode.mockResolvedValue({ outcome: 'looser', mode: 'auto' })
    await show('plan mode')
    await click('Manual')
    expect(screen.getByRole('alert')).toHaveTextContent(/Careful: the agent was left in Auto, which asks you less than Manual.*without asking you.*Change it now/)
    expect(onNotice).toHaveBeenLastCalledWith({ text: expect.stringContaining('left in Auto') })
    expect(onDone).not.toHaveBeenCalled()
  })

  it('follows the agent while it is open, but not over a choice that is being made', async () => {
    vi.useFakeTimers()
    try {
      const now = (mode: string) => api.getChatModes.mockResolvedValue({ modes: ['ask', 'plan', 'auto'], began: 'ask', now: mode, harness: 'claude' })
      now('ask')
      await show('manual mode')
      now('plan') // in Terminal
      await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(option('Plan')).toBeChecked()
      api.getChatModes.mockRejectedValue(new Error('gone'))
      await act(() => vi.advanceTimersByTimeAsync(2100))
      expect(option('Plan')).toBeChecked()
      expect(screen.queryByRole('status')).toBeNull()
      api.chooseChatMode.mockReturnValue(new Promise(() => {}))
      await click('Manual')
      const asked = api.getChatModes.mock.calls.length
      await act(() => vi.advanceTimersByTimeAsync(5000))
      expect(api.getChatModes).toHaveBeenCalledTimes(asked)
    } finally {
      vi.useRealTimers()
    }
  })

  it('changes nothing while the agent works', async () => {
    await show('manual mode', true)
    expect(option('Auto')).toBeDisabled()
  })
})

describe('permission modes', () => {
  it('are known from the words of the daemon', () => {
    expect(modeShown('workspace access, approvals reviewed automatically')).toBe('auto')
    expect(modeShown("don't ask")).toBeUndefined()
    expect(asksLess(undefined, 'accept_edits')).toBe(true)
    expect(asksLess('plan', 'ask')).toBe(false)
    expect(asksLess('auto', 'yolo')).toBe(true)
  })

  it('are the confirmed one until the agent has a newer turn, or tells another', () => {
    const told = { model: 'GPT-6 Sol', mode: 'read only, asks first' }
    const chosen = { mode: 'full access, never asks', told: 'read only, asks first', turn: '1.0' }
    expect(currentSetup(told, {}, chosen, '1.0').mode).toBe('full access, never asks')
    expect(currentSetup({ ...told }, { began: { mode: 'read only, asks first' } }, chosen, '1.0').mode).toBe('full access, never asks')
    expect(currentSetup(told, {}, chosen, '2.0').mode).toBe('read only, asks first')
    expect(currentSetup({ ...told, mode: 'workspace access, asks first' }, {}, chosen, '1.0').mode).toBe('workspace access, asks first')
    expect(currentSetup(told, { now: { mode: 'plan mode' } }, chosen, '1.0').mode).toBe('plan mode')
    expect(shownAs('codex', 'yolo')).toBe('full access, never asks')
    expect(shownAs('claude', 'yolo')).toBe('bypass permissions')
  })

  it('come from what Codex said on its screen before its conversation tells any', () => {
    expect(currentSetup(undefined, { began: { mode: 'full access, never asks' } }).mode).toBe('full access, never asks')
    expect(currentSetup({ mode: 'read only, asks first' }, { began: { mode: 'full access, never asks' } }).mode).toBe('read only, asks first')
  })
})
