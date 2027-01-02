import { vi } from 'vitest'
import type { Task, TaskBoard, TaskBoards, TaskDetail, TaskField, TaskListing } from '../api/tasks'

// A source of tickets for the tests of the Tasks page. It is none of the real ones.
// The mocks import this file, so it imports no code of the app.

export const taskApi = {
  boards: vi.fn(), list: vi.fn(), ticket: vi.fn(), history: vi.fn(), create: vi.fn(), change: vi.fn(), comment: vi.fn(), prompt: vi.fn(), link: vi.fn(), look: vi.fn(), apply: vi.fn(), started: vi.fn(),
}

export const taskClient = {
  getTaskBoards: () => taskApi.boards(),
  getTasks: (...args: unknown[]) => taskApi.list(...args),
  getTask: (...args: unknown[]) => taskApi.ticket(...args),
  getTaskHistory: (...args: unknown[]) => taskApi.history(...args),
  createTask: (...args: unknown[]) => taskApi.create(...args),
  changeTasks: (...args: unknown[]) => taskApi.change(...args),
  lookTasks: (...args: unknown[]) => taskApi.look(...args),
  applyTasks: (...args: unknown[]) => taskApi.apply(...args),
  commentTask: (...args: unknown[]) => taskApi.comment(...args),
  linkSession: (...args: unknown[]) => taskApi.link(...args),
  startedTask: (...args: unknown[]) => taskApi.started(...args),
  getActionPrompt: (...args: unknown[]) => taskApi.prompt(...args),
}

export const field = (id: string, kind: TaskField['kind'], more: Partial<TaskField> = {}): TaskField => ({
  id, name: id[0].toUpperCase() + id.slice(1), kind, values: [], change: true, bulk: false, new: false, required: false, ...more,
})

export const boardOf = (more: Partial<TaskBoard> = {}): TaskBoard => ({
  id: 'b', name: 'Board', parent: 'Epic',
  statuses: [{ name: 'Open', state: 'todo' }, { name: 'Doing', state: 'doing' }, { name: 'Shut', state: 'done' }],
  fields: [
    field('title', 'line', { new: true, required: true }),
    field('status', 'choice', { values: ['Open', 'Doing', 'Shut'], bulk: true }),
    field('labels', 'list', { values: ['red', 'blue'], bulk: true, new: true }),
    field('text', 'text', { new: true }),
  ],
  can: { create: true, comment: true, comments: true, history: true, closed: true, search: true, merge: false, split: false, order: false, bulk: 'each' },
  ...more,
})

export const readOnly = (): TaskBoard => {
  const board = boardOf({ why_not: 'Turn on writing to change them.' })
  return {
    ...board,
    fields: board.fields.map((one) => ({ ...one, change: false, bulk: false, new: false })),
    can: { ...board.can, create: false, comment: false, comments: false, history: false, closed: false, search: false, bulk: undefined },
  }
}

export const boardsOf = (...boards: TaskBoard[]): TaskBoards => ({ source: { id: 's', name: 'A source', none: 'Make one with: make-a-board' }, boards })

export const taskOf = (key: string, more: Partial<Task> = {}): Task => ({
  key, title: `Title of ${key}`, is_epic: false, status: 'Open', state: 'todo', labels: [], people: [], blocked_by: [], session_ids: [], actions: [], ...more,
})

export const detailOf = (task: Task, more: Partial<TaskDetail> = {}): TaskDetail => ({
  ...task, text: 'Some *text*', members: [], depends_on: [], blocks: [], replaced_by: [],
  moves: [{ name: 'Open', state: 'todo' }, { name: 'Doing', state: 'doing' }],
  editable: ['title', 'status', 'labels', 'text'], can_comment: true, comments: [], ...more,
})

export const listOf = (items: Task[], more: Partial<TaskListing> = {}): TaskListing => ({
  items, truncated: false, loading: false, fetched_at: new Date(Date.now() - 2 * 3600_000).toISOString(), ...more,
})

/** The source has these tickets until something changes them. */
export function serve(items: Task[], board = boardOf()) {
  taskApi.boards.mockResolvedValue(boardsOf(board))
  taskApi.list.mockResolvedValue(listOf(items))
  taskApi.ticket.mockImplementation((_board: string, key: string) => {
    const task = items.find((one) => one.key === key)
    return task ? Promise.resolve(detailOf(task)) : Promise.reject(new Error('There is no such ticket.'))
  })
}

/** Whether there is room for the ticket beside the list. */
export const onScreen = (wide: boolean) =>
  vi.stubGlobal('matchMedia', (query: string) => ({ matches: wide === query.includes('min-width'), media: query, addEventListener() {}, removeEventListener() {} }))
