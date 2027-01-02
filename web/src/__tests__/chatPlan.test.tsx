import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { APIError, type ChatEntry, type ChatPlan, type Wait } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), getChatPlan: vi.fn(), answerChatPlan: vi.fn(),
  getChatCommands: vi.fn(async () => []), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const wait: Wait = { key: 'k', name: 's', asks: 'plan', session_id: 'c', cwd: '/work', outside: false, message: 'Plan to approve', since: AT }
const PLAN: ChatPlan = { reading: 'r.1', id: 'p1', text: '# Pay once\n\nPay **each** refund once.\n\n1. Write the row\n2. Pay', choices: [{ number: 1, label: 'Yes, and bypass permissions' }, { number: 2, label: 'Yes, manually' }, { number: 3, label: 'Tell Claude what to change', own: true }] }
const go: ChatEntry = { id: '10.0', kind: 'user', at: AT, text: 'go' }
const TITLE = 'The agent wants your approval for its plan'

const onTerminal = vi.fn()
let session = 0
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}, entries = [go]) => {
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries, newer: 'c~1~99', turn: 'running' }).mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~99' }))
  const base = { sessionId: `s${++session}`, state: 'running' as const, canWrite: true, wait, onTerminal, onMenu: vi.fn() }
  const view = render(<ChatView {...base} {...props} />)
  await pass(0)
  return { ...view, update: (more: Partial<Parameters<typeof ChatView>[0]>) => view.rerender(<ChatView {...base} {...props} {...more} />) }
}
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
const card = () => within(screen.getByRole('region', { name: TITLE }))
const click = async (name: string | RegExp) => {
  fireEvent.click(card().getByRole('button', { name }))
  await pass(0)
}

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Element.prototype.scrollIntoView = vi.fn()
  Object.values(api).forEach((f) => f.mockReset())
  api.getChatCommands.mockResolvedValue([])
  api.getAgentScreen.mockResolvedValue({ hold: 'plan', text: '', reading: '', answered: false })
  api.getChatPlan.mockResolvedValue(PLAN)
  api.answerChatPlan.mockResolvedValue({ outcome: 'delivered' })
  onTerminal.mockReset()
})
afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('a plan to approve', () => {
  it('is there to read, with the agent’s own choices below', async () => {
    await show()
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    expect(card().getAllByRole('listitem')).toHaveLength(2)
    expect(card().getAllByRole('button').map((b) => b.textContent)).toEqual(['1Yes, and bypass permissions', '2Yes, manually', '3Tell Claude what to change', 'CancelEsc', 'Open Terminal'])
    expect(api.getTerminalScreen).not.toHaveBeenCalled()
    expect(screen.queryByRole('textbox')).toBeNull()
  })

  it('is approved by a tap, for the plan that was read', async () => {
    await show()
    await click(/Yes, manually/)
    expect(api.answerChatPlan).not.toHaveBeenCalled() // the tap was meant for what was there before
    await pass(1000)
    await click(/Yes, manually/)
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(`s${session}`, { plan: 'p1', number: 2, label: 'Yes, manually', own: '', reading: 'r.1' })
    expect(card().getByRole('status')).toHaveTextContent('The agent has your answer')
    api.getChatPlan.mockResolvedValue({ id: '', text: '', choices: [], reading: 'r.9' })
    await pass(6000)
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    await click(/Yes, and bypass/)
    expect(api.answerChatPlan).toHaveBeenCalledOnce()
  })

  it('is found on the screen when nobody announces it, and leaves with its dialog', async () => {
    await show({ wait: undefined })
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    api.getChatPlan.mockResolvedValue({ ...PLAN, reading: 'r.2' })
    await pass(2100)
    fireEvent.keyDown(document.body, { key: '2' })
    await pass(0)
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(`s${session}`, { plan: 'p1', number: 2, label: 'Yes, manually', own: '', reading: 'r.2' })
    expect(api.pressChatKey).not.toHaveBeenCalled()
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', reading: '', answered: false })
    await pass(2100)
    expect(screen.queryByRole('region', { name: TITLE })).toBeNull()
  })

  it('gives way to another dialog on the screen', async () => {
    api.getAgentScreen.mockResolvedValue({ hold: 'request', text: '────────────────────\n Run it?\n ❯ 1. Yes\n   2. No\n\n esc to cancel', reading: 'r.1', answered: false })
    await show()
    expect(screen.queryByRole('region', { name: TITLE })).toBeNull()
    expect(screen.getByRole('button', { name: '1. Yes' })).toBeInTheDocument()
  })

  it('gives way to a menu that takes its place while it is still announced, and takes no key for what is not in sight', async () => {
    await show()
    await pass(1000)
    api.getAgentScreen.mockResolvedValue({ hold: 'unknown', text: `${'─'.repeat(60)}\n  Update permissions\n\n› 1. Ask me\n  2. Full access\n\n  enter select · esc back`, reading: 'r.5', answered: false })
    api.getChatPlan.mockResolvedValue({ id: '', text: '', choices: [], reading: 'r.5' })
    api.pressChatKey.mockResolvedValue({ pressed: true })
    const keys = ['Enter', 'ArrowDown', '9']
    for (let ms = 0; ms < 5000; ms += 250) {
      const planIsThere = screen.queryByRole('region', { name: TITLE }) !== null
      if (planIsThere) {
        for (const key of keys) {
          fireEvent.keyDown(document.body, { key })
          fireEvent.keyUp(document.body, { key })
        }
        expect(api.pressChatKey).not.toHaveBeenCalled()
      }
      await pass(250)
      // The screen was read every two seconds, and what it has is there at once.
      if (ms >= 2000) expect(screen.queryByRole('region', { name: TITLE })).toBeNull()
    }
    const menu = within(screen.getByRole('region', { name: 'Waiting on the agent’s screen' }))
    expect(menu.getByRole('button', { name: '2. Full access' })).toBeInTheDocument()
    fireEvent.keyDown(document.body, { key: '2' })
    await pass(0)
    expect(api.pressChatKey).toHaveBeenCalledExactlyOnceWith(`s${session}`, '2', expect.objectContaining({ reading: 'r.5' }))
    expect(api.answerChatPlan).not.toHaveBeenCalled()
  })

  it('leads to Terminal without choices when SessionBay only looks', async () => {
    api.getTerminalScreen.mockResolvedValue({ text: `${'─'.repeat(60)}\n  Something\n\n› 1. Yes\n  2. No\n\n  esc back` })
    await show({ canWrite: false })
    expect(card().getAllByRole('button').map((b) => b.textContent)).toEqual(['Answer in Terminal'])
    fireEvent.keyDown(document.body, { key: '1' })
    expect(api.pressChatKey).not.toHaveBeenCalled()
  })

  it('goes back with what should change, which a look at the terminal does not lose', async () => {
    const { unmount } = await show()
    const id = `s${session}`
    await pass(1000)
    await click(/Tell Claude/)
    const words = () => card().getByRole('textbox', { name: 'Tell Claude what to change' })
    expect(words()).toHaveFocus()
    expect(card().getByRole('button', { name: 'Send changes' })).toBeDisabled()
    fireEvent.change(words(), { target: { value: ' Use SQLite ' } })
    unmount()
    await show({ sessionId: id })
    expect(words()).toHaveValue(' Use SQLite ')
    await click('Send changes')
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(id, { plan: 'p1', number: 3, label: 'Tell Claude what to change', own: 'Use SQLite', reading: 'r.1' })
  })

  it('gives its place to a newer one, which a tap for the old one cannot approve', async () => {
    await show()
    await pass(1000)
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: 'p2', text: '# Pay twice' })
    await pass(2000)
    expect(card().queryByRole('heading', { name: 'Pay once' })).toBeNull()
    await click(/Yes, manually/)
    expect(api.answerChatPlan).not.toHaveBeenCalled()
    await pass(1000)
    await click(/Yes, manually/)
    expect(api.answerChatPlan.mock.calls[0][1].plan).toBe('p2')
  })

  it.each([
    ['refused', async () => ({ outcome: 'refused', reason: 'question' }), /not on the agent’s screen now, so nothing was sent/, true],
    ['typed over in Terminal', async () => ({ outcome: 'refused', reason: 'busy' }), /^Somebody types in Terminal, .* so nothing was sent\. Try again in a moment\.$/, true],
    ['turned down by the daemon', async () => { throw new APIError('It does not fit.', 400, {}) }, /It does not fit/, true],
    ['not confirmed', async () => ({ outcome: 'unconfirmed' }), /may not have arrived/, false],
    ['lost on the way', async () => { throw new TypeError('network') }, /may not have arrived/, false],
  ])('says so when an answer was %s', async (_, answer, text, again) => {
    api.answerChatPlan.mockImplementation(answer)
    await show()
    await pass(1000)
    await click(/Yes, manually/)
    expect(card().getByRole('alert')).toHaveTextContent(text)
    expect(card().queryByRole('button', { name: /Yes, manually/ }) !== null).toBe(again)
  })

  it('takes the keys of a keyboard, but not those of a text', async () => {
    await show()
    await pass(1000)
    fireEvent.keyDown(document.body, { key: '3' })
    const words = card().getByRole('textbox')
    expect(words).toHaveFocus()
    fireEvent.keyDown(words, { key: '1' })
    expect(api.answerChatPlan).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, { key: 'Escape' })
    await pass(0)
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(`s${session}`, { plan: 'p1', number: 0, label: '', own: '', reading: 'r.1' })
  })

  it('keeps the words that could not be sent while somebody types in Terminal', async () => {
    api.answerChatPlan.mockResolvedValue({ outcome: 'refused', reason: 'busy' })
    await show()
    await pass(1000)
    fireEvent.keyDown(document.body, { key: '3' })
    fireEvent.change(card().getByRole('textbox'), { target: { value: 'Pay twice' } })
    await click('Send changes')
    expect(card().getByRole('alert')).toHaveTextContent('Somebody types in Terminal')
    expect(card().getByRole('textbox')).toHaveValue('Pay twice')
  })

  it('without its text says so, and leads to the terminal', async () => {
    api.getChatPlan.mockResolvedValue({ id: '', text: '', choices: [], reading: 'r.9' })
    await show()
    expect(card().getByText(/does not have the text of this plan/)).toBeInTheDocument()
    await click('Answer in Terminal')
    expect(onTerminal).toHaveBeenCalledOnce()
  })

  it.each([
    ['open', {}, false],
    ['perhaps answered', { maybeAnswered: true }, true],
  ])('can be read but not answered when it may not be the one on the screen (%s)', async (_, more, answered) => {
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: '', choices: [], ...more })
    await show()
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    expect(card().getByText(/cannot tell whether the plan below is the one on the agent’s screen/).textContent!.includes('You may have answered it already')).toBe(answered)
    expect(card().getAllByRole('button').map((b) => b.textContent)).toEqual(['Answer in Terminal'])
    await pass(1000)
    for (const key of ['1', '2', 'Escape']) fireEvent.keyDown(document.body, { key })
    await pass(0)
    expect(api.answerChatPlan).not.toHaveBeenCalled()
  })

  it('that is known, on a screen too small for its choices, is read here and answered in the terminal', async () => {
    api.getChatPlan.mockResolvedValue({ ...PLAN, choices: [], clipped: true })
    await show()
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    expect(card().getByText(/open in a small window/)).toBeInTheDocument()
    expect(card().queryByText(/cannot tell/)).toBeNull()
    expect(card().getAllByRole('button').map((b) => b.textContent)).toEqual(['Answer in Terminal'])
  })

  it.each([
    ['SessionBay cannot type into the session', { canWrite: false }, PLAN],
    ['the plan is there only in part', {}, { ...PLAN, cut: true }],
  ])('can be read but not approved when %s', async (_, props, plan) => {
    api.getChatPlan.mockResolvedValue(plan)
    await show(props)
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    expect(card().getAllByRole('button').map((b) => b.textContent)).toEqual(['Answer in Terminal'])
  })

  it('stays through one look at a screen that is being drawn, not through two', async () => {
    await show()
    api.getChatPlan.mockResolvedValue({ id: '', text: '', choices: [], reading: 'r.9' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    await pass(2000)
    expect(card().queryByRole('heading', { name: 'Pay once' })).toBeNull()
  })

  it('shows once when the conversation has it already, and stays there', async () => {
    const written: ChatEntry = { id: '20.0', kind: 'plan', at: AT, text: PLAN.text }
    const { update } = await show({}, [go, written])
    expect(screen.getAllByRole('heading', { name: 'Pay once' })).toHaveLength(1)
    api.getAgentScreen.mockResolvedValue({ hold: '', text: '', reading: '', answered: false })
    update({ wait: undefined })
    await pass(2100)
    const plan = within(screen.getByRole('region', { name: 'Plan' }))
    expect(plan.getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    api.getChatPlan.mockResolvedValue({ id: '', text: '', choices: [], reading: 'r.9' })
    update({ wait: { ...wait, key: 'k2' } })
    await pass(0)
    expect(screen.getAllByRole('heading', { name: 'Pay once' })).toHaveLength(1)
    expect(card().getByText(/cannot tell whether the plan above is the one on the agent’s screen/)).toBeInTheDocument()
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: '', choices: [], reading: 'r.10' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
    expect(screen.getAllByRole('heading', { name: 'Pay once' })).toHaveLength(1)
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: '', text: '# Pay twice', choices: [], reading: 'r.11' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay twice' })).toBeInTheDocument()
    expect(within(screen.getByRole('region', { name: 'Plan' })).getByRole('heading', { name: 'Pay once' })).toBeInTheDocument()
  })

  it('counts a key only while its choice is in sight', async () => {
    await show()
    await pass(1000)
    let top = 900 // far below what is in sight
    vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
      return this.matches('[role=log]') ? new DOMRect(0, 0, 400, 600) : new DOMRect(0, top, 400, 44)
    })
    for (const key of ['1', '2', '3', 'Escape']) fireEvent.keyDown(document.body, { key })
    top = 580 // only in part
    fireEvent.keyDown(document.body, { key: '1' })
    top = 500 // the first line, but not the last
    vi.spyOn(card().getByRole('button', { name: /Tell Claude/ }), 'getBoundingClientRect').mockReturnValueOnce(new DOMRect(0, 600, 400, 44))
    fireEvent.keyDown(document.body, { key: '1' })
    await pass(0)
    expect(api.answerChatPlan).not.toHaveBeenCalled()
    expect(screen.queryByRole('textbox')).toBeNull()
    top = 500
    fireEvent.keyDown(document.body, { key: '2' })
    await pass(0)
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(`s${session}`, { plan: 'p1', number: 2, label: 'Yes, manually', own: '', reading: 'r.1' })
  })

  it('keeps the words, and the field, when a newer plan comes', async () => {
    await show()
    await pass(1000)
    await click(/Tell Claude/)
    fireEvent.change(card().getByRole('textbox'), { target: { value: 'Use SQLite' } })
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: 'p2', text: '# Pay twice' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay twice' })).toBeInTheDocument()
    expect(card().getByRole('textbox')).toHaveValue('Use SQLite')
    expect(card().getByRole('textbox')).toHaveFocus()
    expect(api.answerChatPlan).not.toHaveBeenCalled()
    await pass(1000)
    await click('Send changes')
    expect(api.answerChatPlan).toHaveBeenCalledExactlyOnceWith(`s${session}`, { plan: 'p2', number: 3, label: 'Tell Claude what to change', own: 'Use SQLite', reading: 'r.1' })
    // Those were for that plan.
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: 'p3', text: '# Pay later' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay later' })).toBeInTheDocument()
    expect(card().queryByRole('textbox')).toBeNull()
  })

  it('says that words may have arrived already, until they are others', async () => {
    api.answerChatPlan.mockResolvedValue({ outcome: 'unconfirmed' })
    const doubt = 'The agent may have this already.'
    await show()
    await pass(1000)
    await click(/Tell Claude/)
    fireEvent.change(card().getByRole('textbox'), { target: { value: 'Use SQLite' } })
    expect(card().queryByText(doubt)).toBeNull()
    await click('Send changes')
    await click('Back to the choices')
    expect(card().getByText(doubt)).toBeInTheDocument()
    api.getChatPlan.mockResolvedValue({ ...PLAN, id: 'p2', text: '# Pay twice' })
    await pass(2000)
    expect(card().getByRole('heading', { name: 'Pay twice' })).toBeInTheDocument()
    expect(card().getByRole('textbox')).toHaveValue('Use SQLite')
    expect(card().getByText(doubt)).toBeInTheDocument()
    fireEvent.change(card().getByRole('textbox'), { target: { value: 'Use SQLite, please' } })
    expect(card().queryByText(doubt)).toBeNull()
  })

  it('takes no key of someone who still types as it comes', async () => {
    await show()
    for (let n = 0; n < 4; n++) {
      await pass(500)
      fireEvent.keyDown(document.body, { key: 'x' })
    }
    fireEvent.keyDown(document.body, { key: '1' })
    await pass(0)
    expect(api.answerChatPlan).not.toHaveBeenCalled()
    await pass(1000)
    fireEvent.keyDown(document.body, { key: '1' })
    await pass(0)
    expect(api.answerChatPlan).toHaveBeenCalledOnce()
  })
})
