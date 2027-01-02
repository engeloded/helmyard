import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { act, renderHook, waitFor } from '@testing-library/react'
import { applyTasks, changeTasks, commentTask, createTask, getTaskBoards, getTaskProjects, linkSession, saveTaskSettings, startedTask } from '../api/tasks'
import { getActionPrompt } from '../api/client'
import { forgetTyped, tellProjects, useEnds, useKept, useTyped } from '../lib/tasks/origins'

const board = { project: 'P', id: 'b', origin: 'first' }
const sent = vi.fn()
const answers = (body: object, status = 200) => () => Promise.resolve(new Response(JSON.stringify(body), { status }))
const bodies = () => sent.mock.calls.filter(([, options]) => options?.method).map(([, options]) => JSON.parse(options.body as string))

beforeEach(() => {
  sent.mockReset()
  vi.stubGlobal('fetch', sent)
})
afterEach(() => vi.unstubAllGlobals())

describe('what a write of a ticket sends', () => {
  it('has the origin of the board that it is for, also once the daemon told another one', async () => {
    const told = (origin: string) => answers({ source: {}, boards: [{ id: 'b', origin: `${origin} b` }], origin })
    sent.mockImplementationOnce(told('first'))
    const { boards: [old] } = await getTaskBoards('P')
    sent.mockImplementationOnce(told('second'))
    const { boards: [now] } = await getTaskBoards('P')
    sent.mockImplementation(answers({ session: {} }))
    for (const at of [old, now]) {
      sent.mockClear()
      await commentTask(at, 'A-1', 'hello')
      await createTask(at, {})
      await changeTasks(at, [], ['A-1'])
      await applyTasks(at, {}, 'code')
      await startedTask(at, 'A-1')
      await saveTaskSettings(at, '{}', 'r1')
      // Also what only reads the ticket for a start.
      await getActionPrompt('build', { key: 'A-1', board: at })
      await linkSession('s1', { project: 'P', board: 'b', origin: at.origin, key: 'A-1' })
      const origins = bodies().map((body) => body.origin ?? body.ticket.origin)
      expect(origins).toEqual(Array(8).fill(at === old ? 'first b' : 'second b'))
    }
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

describe('a project whose tickets come from somewhere else', () => {
  /** Something open for the board, and what was put aside. */
  const open = (project: string, board = 'b') => renderHook(() => {
    useTyped(() => [{ project, board, label: 'x', text: 'typed' }])
    return { ends: useEnds(project, board), kept: useKept() }
  })
  const projects = (...all: object[]) => answers({ projects: all })
  const boards = (...all: [id: string, origin: string, problem?: string][]) => answers({ source: {}, origin: 'of', boards: all.map(([id, origin, problem]) => ({ id, origin, problem })) })
  /** The daemon tells these boards. */
  const tell = async (project: string, ...all: Parameters<typeof boards>) => {
    sent.mockImplementationOnce(boards(...all))
    await act(async () => void (await getTaskBoards(project)))
  }
  beforeEach(() => forgetTyped())

  it('ends what is open once a write was refused for it, and keeps what was typed', async () => {
    const refused = answers({ error: 'No.', reason: 'elsewhere' }, 409)
    const comment = () => commentTask({ project: 'Q', id: 'b', origin: 'of 1' }, 'A-1', 'typed')
    await tell('Q', ['b', 'of 1'])
    const { result } = open('Q')
    // Another refusal says nothing about the source.
    sent.mockImplementationOnce(answers({ error: 'No.', reason: 'forbidden' }, 409))
    await expect(comment()).rejects.toThrow('No.')
    expect(sent).toHaveBeenCalledTimes(2)
    expect(result.current).toEqual({ ends: 0, kept: [] })
    // The board is another one in the same source, which only the boards tell.
    sent.mockImplementationOnce(refused).mockImplementationOnce(projects({ name: 'Q', origin: 'of' })).mockImplementationOnce(boards(['b', 'of 2']))
    await expect(comment()).rejects.toThrow('No.')
    await waitFor(() => expect(result.current).toEqual({ ends: 1, kept: [{ project: 'Q', board: 'b', label: 'x', text: 'typed' }] }))
    sent.mockImplementationOnce(refused).mockImplementationOnce(projects({ name: 'Q', origin: 'new' })).mockImplementationOnce(answers({}, 502))
    await expect(comment()).rejects.toThrow('No.')
    await waitFor(() => expect(result.current.ends).toBe(2))
  })

  it('ends only what is open for a board that is gone or another one', async () => {
    await tell('R', ['a', 'of 1'], ['b', 'of 2'])
    await tell('S', ['a', 'of 1'])
    const [a, b, s] = [open('R', 'a'), open('R', 'b'), open('S', 'a')]
    const ends = () => [a, b, s].map(({ result }) => result.current.ends)
    await tell('R', ['0', 'of 3'], ['a', 'of 1'], ['b', 'of 2'])
    // A problem can pass, also one that hides where the board is.
    await tell('R', ['a', 'of 1', 'Jira is being asked.'], ['b', 'of', 'A slip in the settings.'])
    await tell('R', ['a', 'of 1'], ['b', 'of 2'])
    expect(ends()).toEqual([0, 0, 0])
    await tell('R', ['a', 'of 1'], ['b', 'of', 'A slip in the settings.'])
    await tell('R', ['a', 'of 1'], ['b', 'of 4'])
    expect(ends()).toEqual([0, 1, 0])
    await tell('R', ['b', 'of 4'])
    expect(ends()).toEqual([1, 1, 0])
    sent.mockImplementationOnce(projects({ name: 'S', origin: 'of' }))
    await act(async () => void (await getTaskProjects()))
    expect(ends()).toEqual([2, 2, 0])
    expect(s.result.current.kept.map(({ board }) => board)).toEqual(['b', 'a', 'a', 'b'])
  })

  it('puts nothing aside after the login has ended', async () => {
    await tell('T', ['b', 'of 1'])
    const { result } = open('T')
    act(() => forgetTyped())
    act(() => tellProjects([]))
    await tell('T', ['b', 'of 2'])
    expect(result.current.kept).toEqual([])
    expect(sessionStorage).toHaveLength(0)
  })
})
