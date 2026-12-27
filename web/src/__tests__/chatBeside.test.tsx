import { act, cleanup, fireEvent, render, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useState, type ComponentProps } from 'react'
import { APIError, type ChatBeside, type ChatEntry } from '@/api/types'
import { ChatView } from '@/components/chat/ChatView'

const api = vi.hoisted(() => ({ getChat: vi.fn(), getChatEntry: vi.fn(), getChatPhoto: vi.fn(), getTerminalScreen: vi.fn(), getAgentScreen: vi.fn(), pressChatKey: vi.fn(), getChatPlan: vi.fn(), answerChatPlan: vi.fn(), getChatBeside: vi.fn(),
  getChatCommands: vi.fn(async () => []), askChatAgent: vi.fn(), getChatResult: vi.fn(), forgetChatResult: vi.fn(async () => {}), sendChatMessage: vi.fn(), getChatMessage: vi.fn(), uploadChatPhoto: vi.fn(), getUploadedChatPhoto: vi.fn() }))
vi.mock('@/api/client', () => api)

const AT = '2026-01-01T12:00:00Z'
const PLAN: ChatBeside = { version: 'v1', name: 'plan-for-review.md', title: 'Pay once', text: '# Pay once\n\n1. Write the row\n   - with a key\n2. Pay', markdown: true, plan: true, waiting: true }
const go: ChatEntry = { id: '10.0', kind: 'user', at: AT, text: 'plan it' }

let session = 0
let turn = 'ended'
const pass = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms))
/** The page has the panel's state. */
function Host(props: ComponentProps<typeof ChatView>) {
  const [open, setOpen] = useState(false)
  return <ChatView {...props} besideOpen={open} onBeside={setOpen} />
}
const show = async (props: Partial<Parameters<typeof ChatView>[0]> = {}) => {
  api.getChat.mockResolvedValueOnce({ conversation: 'c~1', entries: [go], newer: 'c~1~99', turn }).mockImplementation(async () => ({ conversation: 'c~1', entries: [], newer: 'c~1~99' }))
  const view = render(<Host sessionId={props.sessionId ?? `b${++session}`} state="running" canWrite onTerminal={vi.fn()} {...props} />)
  await pass(0)
  return view
}
const planButton = () => screen.queryByRole('button', { name: 'Plan' })
const open = async () => {
  fireEvent.click(planButton()!)
  await pass(0)
  return within(screen.getByRole('dialog', { name: 'Plan' }))
}
const click = async (el: HTMLElement) => {
  fireEvent.click(el)
  await pass(0)
}
const lost = () => new TypeError('Failed to fetch')
const comment = (sheet: ReturnType<typeof within>) => sheet.getByRole('textbox', { name: 'Comment' })
const writes = (sheet: ReturnType<typeof within>, value: string) => fireEvent.change(comment(sheet), { target: { value } })
/** A request whose answer the test gives. */
const held = <T,>() => {
  let answer!: (value: T) => void
  let fail!: (error: unknown) => void
  const promise = new Promise<T>((yes, no) => ([answer, fail] = [yes, no]))
  return { promise, answer, fail }
}
const messages = () => api.sendChatMessage.mock.calls.map(([, { id: _, ...message }]) => message)

beforeEach(() => {
  vi.useFakeTimers()
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} })
  Object.values(api).forEach((f) => f.mockReset())
  api.getChatCommands.mockResolvedValue([])
  api.getAgentScreen.mockResolvedValue({ hold: '', text: '', reading: '', answered: false })
  api.getChatBeside.mockResolvedValue(PLAN)
  api.sendChatMessage.mockResolvedValue({ outcome: 'delivered' })
  turn = 'ended'
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.restoreAllMocks()
  vi.useRealTimers()
  vi.unstubAllGlobals()
})

describe('the file beside the conversation', () => {
  it('has a button only while there is one', async () => {
    api.getChatBeside.mockResolvedValue({ version: '' })
    await show()
    expect(planButton()).toBeNull()
    api.getChatBeside.mockResolvedValue(PLAN)
    await pass(3000)
    expect(planButton()).toBeInTheDocument()
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('is named by its title when it is no plan, and has no Start', async () => {
    api.getChatBeside.mockResolvedValue({ version: 'v1', name: 'notes.txt', title: 'notes.txt', text: 'one\n# two\n' })
    await show()
    await click(screen.getByRole('button', { name: 'notes.txt' }))
    const sheet = within(screen.getByRole('dialog', { name: 'notes.txt' }))
    expect(sheet.getByText('# two')).toBeInTheDocument()
    expect(sheet.queryByRole('button', { name: 'Start' })).toBeNull()
    await click(sheet.getByText('one'))
    fireEvent.change(sheet.getByRole('textbox', { name: 'Comment' }), { target: { value: 'why?' } })
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(messages()).toEqual([{ text: 'On notes.txt: why?\n\nThis is about “one”.', photos: [] }])
  })

  it('follows the text, which comes only when it is new', async () => {
    await show()
    const sheet = await open()
    expect(sheet.getByRole('heading', { name: 'Pay once', level: 3 })).toBeInTheDocument()
    api.getChatBeside.mockResolvedValue({ ...PLAN, text: undefined, waiting: false })
    await pass(3000)
    expect(api.getChatBeside).toHaveBeenLastCalledWith(expect.anything(), 'v1')
    expect(sheet.getByText('Pay')).toBeInTheDocument()
    expect(sheet.queryByRole('button', { name: 'Start' })).toBeNull()
    api.getChatBeside.mockResolvedValue({ ...PLAN, version: 'v2', text: '# Pay once\n\nPay twice' })
    await pass(3000)
    expect(sheet.getByText('Pay twice')).toBeInTheDocument()
    expect(sheet.getByRole('button', { name: 'Start' })).toBeEnabled()
  })

  it('begins with the version that is shown, and leaves the draft alone', async () => {
    await show()
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'a draft' } })
    const sheet = await open()
    await click(sheet.getByRole('button', { name: 'Start' }))
    expect(messages()).toEqual([{ text: '', photos: [], start: 'v1' }])
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('a draft')
  })

  it('says why it did not begin', async () => {
    api.sendChatMessage.mockResolvedValue({ outcome: 'refused', reason: 'changed' })
    await show()
    const sheet = await open()
    await click(sheet.getByRole('button', { name: 'Start' }))
    expect(sheet.getByRole('alert')).toHaveTextContent('This is not the plan that waits now')
    expect(sheet.getByRole('button', { name: 'Start' })).toBeEnabled()
  })

  it('does not begin while the agent works, or before a comment is sent', async () => {
    turn = 'running'
    const view = await show()
    expect((await open()).getByRole('button', { name: 'Start' })).toBeDisabled()
    view.unmount()
    turn = 'ended'
    await show()
    const sheet = await open()
    fireEvent.change(sheet.getByRole('textbox', { name: 'Comment' }), { target: { value: 'wait' } })
    expect(sheet.getByRole('button', { name: 'Start' })).toBeDisabled()
  })

  it('takes a comment on one line', async () => {
    await show()
    const sheet = await open()
    await click(sheet.getByText('Write the row'))
    expect(sheet.getByText('About “Write the row”')).toBeInTheDocument()
    fireEvent.change(sheet.getByRole('textbox', { name: 'Comment' }), { target: { value: 'in one transaction' } })
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(messages()).toEqual([{ text: "On the plan: in one transaction\n\nThis is about “Write the row” in plan-for-review.md. Don't start the plan yet.", photos: [] }])
    expect(sheet.getByRole('status')).toHaveTextContent('Your comment went to the agent.')
    expect(sheet.getByRole('textbox', { name: 'Comment' })).toHaveValue('')
    expect(sheet.queryByText(/^About “/)).toBeNull()
  })

  it('keeps a comment that was not sent, also after a look at the terminal', async () => {
    api.sendChatMessage.mockResolvedValue({ outcome: 'refused', reason: 'draft' })
    const view = await show({ sessionId: 'kept' })
    let sheet = await open()
    fireEvent.change(sheet.getByRole('textbox', { name: 'Comment' }), { target: { value: 'pay less' } })
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(sheet.getByRole('alert')).toHaveTextContent('Your comment was not sent.')
    view.unmount()
    await show({ sessionId: 'kept' })
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('')
    sheet = await open()
    expect(sheet.getByRole('textbox', { name: 'Comment' })).toHaveValue('pay less')
  })

  it.each([
    ['a "changed" that came late', () => api.getChatMessage.mockResolvedValue({ outcome: 'refused', reason: 'changed' }), 'This is not the plan that waits now'],
    ['a request that never arrived', () => api.getChatMessage.mockRejectedValue(new APIError('no such message', 404, {})), 'Start did not reach the agent'],
    ['nobody knowing', () => api.getChatMessage.mockResolvedValue({ outcome: 'unconfirmed' }), 'It is not known whether the agent has begun'],
    ['no connection', () => api.getChatMessage.mockRejectedValue(lost()), 'It is not known whether the agent has begun'],
  ])('never makes text of a Start: %s', async (_, answers, says) => {
    api.sendChatMessage.mockRejectedValue(lost())
    answers()
    await show()
    fireEvent.change(screen.getByRole('textbox', { name: 'Message' }), { target: { value: 'a draft' } })
    const sheet = await open()
    await click(sheet.getByRole('button', { name: 'Start' }))
    api.getChatBeside.mockResolvedValue({ ...PLAN, version: 'v2' })
    await pass(50_000)
    expect(sheet.getByRole('alert')).toHaveTextContent(says)
    expect(comment(sheet)).toHaveValue('')
    api.sendChatMessage.mockResolvedValue({ outcome: 'delivered' })
    await click(sheet.getByRole('button', { name: 'Start' }))
    expect(messages()).toEqual([{ text: '', photos: [], start: 'v1' }, { text: '', photos: [], start: 'v2' }])
    expect(screen.queryByRole('dialog')).toBeNull()
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('a draft')
    expect(screen.queryByText('This message may not have arrived')).toBeNull()
  })

  it('closes only when it is known that the agent has begun', async () => {
    api.sendChatMessage.mockRejectedValue(lost())
    api.getChatMessage.mockRejectedValueOnce(lost()).mockResolvedValue({ outcome: 'delivered' })
    await show()
    const sheet = await open()
    await click(sheet.getByRole('button', { name: 'Start' }))
    expect(sheet.getByRole('status')).toHaveTextContent('Sending…')
    expect(sheet.getByRole('button', { name: 'Start' })).toBeDisabled()
    await pass(2000)
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('says in the conversation what came of it when it is closed', async () => {
    const request = held()
    api.sendChatMessage.mockReturnValue(request.promise)
    await show()
    let sheet = await open()
    await click(sheet.getByRole('button', { name: 'Start' }))
    await click(sheet.getByRole('button', { name: 'Close' }))
    request.answer({ outcome: 'refused', reason: 'changed' })
    await pass(0)
    expect(screen.getByText(/^This is not the plan that waits now/)).toBeInTheDocument()
    sheet = await open()
    expect(sheet.getByRole('alert')).toHaveTextContent('This is not the plan that waits now')
    await click(sheet.getByRole('button', { name: 'Close' }))
    expect(screen.queryByText(/^This is not the plan that waits now/)).toBeNull()
  })

  it('keeps what is written while a comment is on its way', async () => {
    const request = held()
    api.sendChatMessage.mockReturnValue(request.promise)
    await show()
    const sheet = await open()
    writes(sheet, 'first')
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(comment(sheet)).toHaveValue('')
    writes(sheet, 'second')
    request.answer({ outcome: 'delivered' })
    await pass(0)
    expect(comment(sheet)).toHaveValue('second')
  })

  it('does not have a comment twice when it is closed on its way', async () => {
    const request = held()
    api.sendChatMessage.mockReturnValue(request.promise)
    await show()
    let sheet = await open()
    writes(sheet, 'once')
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    await click(sheet.getByRole('button', { name: 'Close' }))
    sheet = await open()
    expect(comment(sheet)).toHaveValue('')
    expect(sheet.getByRole('button', { name: 'Send comment' })).toBeDisabled()
    request.answer({ outcome: 'delivered' })
    await pass(0)
    expect(sheet.getByRole('status')).toHaveTextContent('Your comment went to the agent.')
    expect(messages()).toHaveLength(1)
  })

  it('has a comment back that never arrived, before what was written since', async () => {
    api.sendChatMessage.mockRejectedValue(lost())
    api.getChatMessage.mockRejectedValue(new APIError('no such message', 404, {}))
    await show()
    const sheet = await open()
    await click(sheet.getByText('Write the row'))
    writes(sheet, 'first')
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    writes(sheet, 'second')
    await pass(2000)
    expect(sheet.getByRole('alert')).toHaveTextContent('Your comment did not arrive.')
    expect(comment(sheet)).toHaveValue('“Write the row”: first\n\nsecond')
    expect(screen.queryByText(/went to the agent/)).toBeNull()
    await click(sheet.getByRole('button', { name: 'Close' }))
    expect(screen.getByRole('textbox', { name: 'Message' })).toHaveValue('')
  })

  it('sends a comment that never arrived with the same id', async () => {
    api.sendChatMessage.mockRejectedValueOnce(lost())
    api.getChatMessage.mockRejectedValue(new APIError('no such message', 404, {}))
    await show()
    const sheet = await open()
    await click(sheet.getByText('Write the row'))
    writes(sheet, 'first')
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    await pass(2000)
    expect(sheet.getByText('About “Write the row”')).toBeInTheDocument()
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    const [first, second] = api.sendChatMessage.mock.calls.map(([, message]) => message)
    expect(second).toEqual(first)
  })

  it('has a comment back that nobody could confirm', async () => {
    api.sendChatMessage.mockResolvedValue({ outcome: 'unconfirmed' })
    await show()
    const sheet = await open()
    writes(sheet, 'maybe')
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(sheet.getByRole('alert')).toHaveTextContent('It is not known whether the agent has your comment')
    expect(comment(sheet)).toHaveValue('maybe')
  })

  it.each(['/clear', '!rm x', '$skill', '#note'])('sends no command with a comment on any file: %s', async (words) => {
    api.getChatBeside.mockResolvedValue({ version: 'v1', name: 'notes.txt', title: 'notes.txt', text: 'one\n' })
    await show()
    await click(screen.getByRole('button', { name: 'notes.txt' }))
    const sheet = within(screen.getByRole('dialog', { name: 'notes.txt' }))
    writes(sheet, words)
    await click(sheet.getByRole('button', { name: 'Send comment' }))
    expect(messages()).toEqual([{ text: `On notes.txt: ${words}`, photos: [] }])
  })

  it('goes when there is no conversation any more', async () => {
    await show()
    api.getChat.mockRejectedValue(new APIError('The conversation has not started yet.', 404, { reason: 'no_conversation' }))
    api.getChatBeside.mockRejectedValue(new APIError('The conversation has not started yet.', 404, { reason: 'no_conversation' }))
    await pass(5000)
    expect(screen.getByText('The conversation has not started yet.')).toBeInTheDocument()
    expect(planButton()).toBeNull()
  })

  it('is only there to read where nothing can be sent', async () => {
    await show({ state: 'dead' })
    const sheet = await open()
    expect(sheet.getByText('Pay')).toBeInTheDocument()
    expect(sheet.queryByRole('textbox')).toBeNull()
    expect(sheet.queryByRole('button', { name: 'Start' })).toBeNull()
    await pass(10_000)
    expect(api.getChatBeside).toHaveBeenCalledTimes(1)
  })

  it('stands beside the conversation where there is room', async () => {
    vi.stubGlobal('matchMedia', (query: string) => ({ matches: query === '(min-width: 1200px)', addEventListener: () => {}, removeEventListener: () => {}, addListener: () => {}, removeListener: () => {} }))
    await show()
    await click(planButton()!)
    expect(screen.queryByRole('dialog')).toBeNull()
    const panel = within(screen.getByRole('complementary', { name: 'Plan' }))
    expect(screen.getByRole('textbox', { name: 'Message' })).toBeInTheDocument()
    await click(panel.getByRole('button', { name: 'Close' }))
    expect(screen.queryByRole('complementary')).toBeNull()
  })
})
