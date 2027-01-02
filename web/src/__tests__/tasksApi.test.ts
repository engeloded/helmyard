import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { commentTask, createTask, getTaskBoards, linkSession } from '../api/tasks'

const board = { project: 'P', id: 'b' }
const sent = vi.fn()
const answers = (body: object, status = 200) => () => Promise.resolve(new Response(JSON.stringify(body), { status }))
const bodies = () => sent.mock.calls.filter(([, options]) => options?.method).map(([, options]) => JSON.parse(options.body as string))

beforeEach(() => {
  sent.mockReset()
  vi.stubGlobal('fetch', sent)
})
afterEach(() => vi.unstubAllGlobals())

describe('what a write of a ticket sends', () => {
  it('names where the tickets came from when the page read them first, also after another reading', async () => {
    sent.mockImplementationOnce(answers({ source: {}, boards: [], origin: 'first' }))
    await getTaskBoards('P')
    sent.mockImplementationOnce(answers({ source: {}, boards: [], origin: 'second' }))
    await getTaskBoards('P')
    sent.mockImplementation(answers({ session: {} }))
    await commentTask(board, 'A-1', 'hello')
    await linkSession('s1', { project: 'P', board: 'b', key: 'A-1' })
    expect(bodies()[0].origin).toBe('first')
    expect(bodies()[1].ticket.origin).toBe('first')
  })

  it('sends a comment and a new ticket with the same id until the daemon has answered', async () => {
    const lost = () => Promise.reject(new TypeError('no line'))
    for (const send of [() => commentTask(board, 'A-1', 'again'), () => createTask(board, { title: ['T'] })]) {
      sent.mockReset()
      sent.mockImplementationOnce(lost).mockImplementationOnce(answers({}, 502)).mockImplementationOnce(answers({ error: 'no' }, 409)).mockImplementation(answers({}))
      for (let i = 0; i < 4; i++) await send().catch(() => {})
      const ids = bodies().map((body) => body.operation)
      expect(ids[0]).toMatch(/^[0-9a-f]{32}$/)
      // A lost line and a proxy are no answer of the daemon. A refusal is one.
      expect(new Set(ids.slice(0, 3)).size).toBe(1)
      expect(ids[3]).not.toBe(ids[0])
    }
  })
})
