import { vi } from 'vitest'
import type { BoardAt, Task, TaskBoard, TaskBoards, TaskDetail, TaskField, TaskListing, TaskQuery } from '../api/tasks'

// A source of tickets for the tests of the Tasks page. It is none of the real ones.
// The mocks import this file, so it imports no code of the app.

export const taskApi = {
  projects: vi.fn(), boards: vi.fn(), list: vi.fn(), ticket: vi.fn(), history: vi.fn(), create: vi.fn(), change: vi.fn(), comment: vi.fn(), prompt: vi.fn(), link: vi.fn(), look: vi.fn(), started: vi.fn(), apply: vi.fn(),
}

/** The tests name a board of the project P by its id, and one of another by both. */
const nameOf = ({ project, id }: BoardAt) => (project === 'P' ? id : `${project}/${id}`)

export const taskClient = {
  getTaskProjects: () => taskApi.projects(),
  getTaskBoards: async (project: string) => {
    const told = (await taskApi.boards(project)) as TaskBoards
    return { ...told, boards: told.boards.map((board) => ({ ...board, project })) }
  },
  getTasks: ({ board, ...query }: TaskQuery, ...more: unknown[]) => taskApi.list({ board: nameOf(board), ...query }, ...more),
  getTask: (board: BoardAt, ...args: unknown[]) => taskApi.ticket(nameOf(board), ...args),
  getTaskHistory: (board: BoardAt, ...args: unknown[]) => taskApi.history(nameOf(board), ...args),
  createTask: (board: BoardAt, ...args: unknown[]) => taskApi.create(nameOf(board), ...args),
  changeTasks: (board: BoardAt, ...args: unknown[]) => taskApi.change(nameOf(board), ...args),
  lookTasks: (board: BoardAt, ...args: unknown[]) => taskApi.look(nameOf(board), ...args),
  applyTasks: (board: BoardAt, ...args: unknown[]) => taskApi.apply(nameOf(board), ...args),
  commentTask: (board: BoardAt, ...args: unknown[]) => taskApi.comment(nameOf(board), ...args),
  linkSession: (...args: unknown[]) => taskApi.link(...args),
  startedTask: (board: BoardAt, ...args: unknown[]) => taskApi.started(nameOf(board), ...args),
  getActionPrompt: (action: string, ticket: { key: string; board: BoardAt }, agent?: string) => taskApi.prompt(action, { ...ticket, board: nameOf(ticket.board) }, agent),
}

export const field = (id: string, kind: TaskField['kind'], more: Partial<TaskField> = {}): TaskField => ({
  id, name: id[0].toUpperCase() + id.slice(1), kind, values: [], change: true, bulk: false, new: false, required: false, ...more,
})

export const boardOf = (more: Partial<TaskBoard> = {}): TaskBoard => ({
  project: 'P', id: 'b', origin: 'seen', name: 'Board', parent: 'Epic',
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

export const boardsOf = (...boards: TaskBoard[]): TaskBoards => ({ source: { id: 's', name: 'A source', none: 'Make one with: `make-a-board`' }, boards })

export const projectOf = (name: string) => ({ name, folder: `/w/${name}`, source: { id: 's', name: 'A source' } })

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
  taskApi.projects.mockResolvedValue([projectOf('P')])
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
