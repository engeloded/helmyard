import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { commentTask, createTask, getTaskBoards, getTaskProjects, linkSession } from '../api/tasks'
import { getActionPrompt } from '../api/client'
import { keptTyped, originOf, readAnew, useTyped } from '../lib/tasks/origins'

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
  it('names where the tickets came from, and takes a new origin when nothing typed holds the old one', async () => {
    sent.mockImplementationOnce(answers({ source: {}, boards: [], origin: 'first' }))
    await getTaskBoards('P')
    sent.mockImplementationOnce(answers({ source: {}, boards: [], origin: 'second' }))
    await getTaskBoards('P')
    sent.mockImplementation(answers({ session: {} }))
    await commentTask(board, 'A-1', 'hello')
    await linkSession('s1', { project: 'P', board: 'b', key: 'A-1' })
    // Also what only reads the ticket for a start.
    await getActionPrompt('build', { key: 'A-1', board })
    expect(bodies()[0].origin).toBe('second')
    expect(bodies()[1].ticket.origin).toBe('second')
    expect(bodies()[2].origin).toBe('second')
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

describe('a write that is refused because the tickets come from somewhere else', () => {
  it('takes the new origin only once nothing typed holds the old one', async () => {
    const elsewhere = { error: 'No.', reason: 'elsewhere' }
    const told = (origin: string) => answers({ projects: [{ name: 'Q', origin }] })
    sent.mockImplementationOnce(told('one'))
    await getTaskProjects()
    const holder = renderHook(({ text }) => useTyped(() => (text ? [{ project: 'Q', label: 'x', text }] : [])), { initialProps: { text: 'typed' } })
    sent.mockImplementationOnce(answers(elsewhere, 409)).mockImplementationOnce(told('two'))
    await expect(commentTask({ project: 'Q', id: 'b' }, 'A-1', 'typed')).rejects.toThrow('No.')
    await waitFor(() => expect(sent).toHaveBeenCalledTimes(3))
    expect(originOf('Q')).toBe('one')
    // Reading anew keeps what was typed, and loads the page again.
    const reload = vi.fn()
    vi.stubGlobal('location', { ...window.location, reload })
    readAnew()
    expect(reload).toHaveBeenCalled()
    expect(keptTyped()).toEqual([{ project: 'Q', label: 'x', text: 'typed' }])
    holder.rerender({ text: '' })
    await waitFor(() => expect(originOf('Q')).toBe('two'))
  })
})
