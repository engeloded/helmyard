import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { renderHook, waitFor } from '@testing-library/react'
import { applyTasks, changeTasks, commentTask, createTask, getTaskBoards, getTaskProjects, linkSession, saveTaskSettings, startedTask } from '../api/tasks'
import { getActionPrompt } from '../api/client'
import { dropKept, useEnds, useKept, useTyped } from '../lib/tasks/origins'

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
    const told = (origin: string) => answers({ source: {}, boards: [{ id: 'b' }], origin })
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
      expect(origins).toEqual(Array(8).fill(at === old ? 'first' : 'second'))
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
  /** Something open for the project, and what was put aside. */
  const open = (project: string) => renderHook(() => {
    useTyped(() => [{ project, label: 'x', text: 'typed' }])
    return { ends: useEnds(project), kept: useKept() }
  })
  beforeEach(() => dropKept())

  it('ends what is open once a write was refused for it, and keeps what was typed', async () => {
    const told = (origin?: string) => answers({ projects: [{ name: 'Q', origin }] })
    const refused = answers({ error: 'No.', reason: 'elsewhere' }, 409)
    const comment = () => commentTask({ project: 'Q', id: 'b', origin: 'one' }, 'A-1', 'typed')
    sent.mockImplementationOnce(told('one'))
    await getTaskProjects()
    const { result } = open('Q')
    // Another refusal says nothing about the source, and neither does a source that did not answer in time.
    sent.mockImplementationOnce(answers({ error: 'No.', reason: 'forbidden' }, 409))
    await expect(comment()).rejects.toThrow('No.')
    sent.mockImplementationOnce(refused).mockImplementationOnce(told(''))
    await expect(comment()).rejects.toThrow('No.')
    await waitFor(() => expect(sent).toHaveBeenCalledTimes(4))
    expect(result.current).toEqual({ ends: 0, kept: [] })
    sent.mockImplementationOnce(refused).mockImplementationOnce(told('two'))
    await expect(comment()).rejects.toThrow('No.')
    await waitFor(() => expect(result.current).toEqual({ ends: 1, kept: [{ project: 'Q', label: 'x', text: 'typed' }] }))
  })

  it('ends also when a board or all of its tickets are gone, and nothing of another project does', async () => {
    const boards = (...all: object[]) => answers({ source: {}, origin: 'same', boards: all })
    sent.mockImplementationOnce(boards({ id: 'a' }, { id: 'b' }))
    await getTaskBoards('R')
    sent.mockImplementationOnce(boards({ id: 'a' }))
    await getTaskBoards('S')
    const [r, s] = [open('R'), open('S')]
    sent.mockImplementationOnce(boards({ id: 'a' }, { id: 'b' }, { id: 'c' }))
    await getTaskBoards('R')
    expect(r.result.current.ends).toBe(0)
    sent.mockImplementationOnce(boards({ id: 'a' }, { id: 'b', problem: 'No.' }, { id: 'c' }))
    await getTaskBoards('R')
    await waitFor(() => expect(r.result.current.ends).toBe(1))
    sent.mockImplementationOnce(answers({ projects: [{ name: 'S', origin: 'same' }] }))
    await getTaskProjects()
    await waitFor(() => expect(r.result.current.ends).toBe(2))
    expect(s.result.current.ends).toBe(0)
    expect(s.result.current.kept.map(({ project }) => project)).toEqual(['R', 'R'])
  })
})
