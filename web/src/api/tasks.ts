import { change, get, sessionPath } from './client'
import { APIError, type Session } from './types'
import { randomId } from '@/lib/pageUse'
import { tellBoards, tellProjects, watched } from '@/lib/tasks/origins'

// The contract for tickets as the page sees it: the types of internal/tracker, which
// docs/tasks-contract.md describes. The pages know no source by name. What a board can do is in it.

export type TaskState = 'doing' | 'todo' | 'later' | 'done' | 'dropped'

export interface TaskStatus {
  name: string
  state: TaskState
}

/** An action of the configuration that a ticket matches. */
export interface TicketAction {
  name: string
  label: string
  agent?: string
}

export interface Task {
  /** Unique on its board. */
  key: string
  url?: string
  title: string
  type?: string
  is_epic: boolean
  status: string
  state: TaskState
  priority?: { name: string; rank: number }
  labels: string[]
  people: string[]
  parent?: string
  /** What it holds, where the source says so in a list. */
  parts?: { total: number; closed: number }
  /** What it waits for that is not done. With `depends_on` in `more` there is more of it. */
  blocked_by: TaskRef[]
  created?: string
  updated?: string
  /** Further fields of the source, by the field's id. */
  extra?: Record<string, string[]>
  /** By field, what a change gives as `from` where that is not the value shown. */
  seen?: Record<string, string>
  /** By field and by the entry as it is shown, the exact one where that is another. */
  names?: Record<string, Record<string, string>>
  /** The fields that have entries which are not shown, or may have. */
  more?: string[]
  /** The statuses that it can go to, where the source knows them without being asked. */
  can_go?: string[]
  /** The sessions that have not ended. */
  session_ids: string[]
  /** In the configuration's order: the first is the main button. */
  actions: TicketAction[]
}

export interface TaskRef {
  key: string
  title?: string
  status?: string
  state?: TaskState
  url?: string
  /** What a change gives to remove it, where that is not the key. */
  entry?: string
  /** It is not on this board: only its url leads to it. */
  away?: boolean
}

export interface TaskComment {
  id: string
  author: string
  at: string
  text: string
}

export interface TaskDetail extends Task {
  text: string
  epic?: TaskRef
  members: TaskRef[]
  depends_on: TaskRef[]
  blocks: TaskRef[]
  replaced_by: TaskRef[]
  related?: TaskRef[]
  /** The statuses that it can go to now. */
  moves: TaskStatus[]
  /** The fields that this login can change on this ticket now. */
  editable: string[]
  /** By field, what editing begins with where that is not the value shown. */
  exact?: Record<string, string>
  can_comment: boolean
  comments: TaskComment[]
  more_comments?: boolean
}

export interface TaskField {
  id: string
  name: string
  /** A source can have kinds that the page does not write: see `isEdited` in lib/tasks/fields. */
  kind: 'choice' | 'line' | 'text' | 'list' | 'tickets' | 'date' | 'number' | 'person' | 'people'
  values: string[]
  change: boolean
  bulk: boolean
  new: boolean
  required: boolean
  default?: string
  /** Each value with an id beside its words: see `choicesOf` in lib/tasks/fields. */
  options?: TaskOption[]
}

export interface TaskOption {
  value: string
  label: string
}

/** A kind of ticket, as the source names it. Level 1 holds normal work. */
export interface TaskType {
  id: string
  name: string
  level: number
  hidden?: boolean
}

/** A board of a project. Two projects can have a board of the same name. */
export interface BoardAt {
  project: string
  id: string
}

/** A board as it was read. What is written to it sends back where its tickets came from then. */
export interface BoardRead extends BoardAt {
  origin: string
}

export interface TaskBoard extends BoardRead {
  name: string
  /** The source's word for a ticket that holds others. */
  parent: string
  statuses: TaskStatus[]
  fields: TaskField[]
  types?: TaskType[]
  can: {
    create: boolean
    comment: boolean
    comments: boolean
    history: boolean
    closed: boolean
    search: boolean
    merge: boolean
    split: boolean
    order: boolean
    bulk?: 'together' | 'each'
  }
  /** What turns on what is held back. */
  why_not?: string
  /** Why this board cannot be used. */
  problem?: string
  /** The same, where the rest is from before: the page sets it, as the problem can pass. */
  passing?: string
  /** It has settings of its own, with a page for them. */
  settings?: boolean
}

/** A ticket, as a session is linked to it. */
export interface TicketAt {
  project: string
  /** Of the board that it was read from. */
  origin: string
  board: string
  key: string
}

/** A project with tickets. */
export interface TaskProject {
  name: string
  folder: string
  folders?: string[]
  source: TaskBoards['source']
}

export interface TaskBoards {
  /** `none` says how to make a board where there is none. */
  source: { id: string; name: string; note?: string; none?: string }
  boards: TaskBoard[]
}

export interface TaskProblem {
  reason: string
  message: string
  since?: string
  retry_at?: string
}

export interface TaskListing {
  items: Task[]
  truncated: boolean
  fetched_at?: string
  /** A newer answer is on its way: ask again soon. */
  loading: boolean
  problem?: TaskProblem
}

export interface TaskQuery {
  board: BoardAt
  closed?: boolean
  q?: string
}

export interface TaskEvent {
  at: string
  who?: string
  what: string
  from?: string
  to?: string
  /** A text changed: from and to are left out. */
  quiet?: boolean
}

export interface TaskHistory {
  events: TaskEvent[]
  since?: string
  truncated: boolean
}

/** One field of one ticket: from what the user saw to a new value, or one entry of a list. */
export interface TaskChange {
  key: string
  field: string
  from?: string
  to?: string
  add?: string
  remove?: string
}

export interface TaskConflict {
  field: string
  from: string
  now: string
  to: string
  /** The `from` of a change that is to replace what is there now. */
  seen: string
}

export interface TaskOutcome {
  key: string
  done: boolean
  conflict?: TaskConflict
  error?: string
  /** Somebody works on it: it is changed once its key is confirmed. */
  confirm?: boolean
  /** No answer came: it may have happened or not. */
  unsure?: boolean
}

export interface TaskMade {
  /** With no key where it left the board at once: see `NOT_HERE` in lib/tasks/fields. */
  ticket: Task
  /** The names of the fields that the source did not take. */
  lost: string[]
  /** It is made and could not be read back: nobody knows what was lost. */
  unread?: boolean
}

/** Changes how tickets hang together: one of the three. */
export interface TaskPlan {
  merge?: { keys: string[]; into: string }
  /** Closed it leads to the parts, kept it goes on beside them, and as a holder it holds them. */
  split?: { key: string; original: 'close' | 'keep' | 'hold'; parts: { title: string; text?: string }[] }
  /** Into an epic in this order, before another ticket there or at the end. To '' takes them out. */
  move?: { keys: string[]; /** The only one that they leave. The same as `to` it is a new order. */ from?: string; to: string; before?: string }
}

/** What a plan would do, or did. */
export interface TaskLook {
  /** Needed to have it done, and not there while a problem is in the way. */
  code?: string
  done: boolean
  created: TaskRef[]
  closed: (TaskRef & { by: string[] })[]
  changed: (TaskRef & { fields: string[] })[]
  /** The epics whose list changes, with what they hold then. */
  holders: (TaskRef & { holds: string[] })[]
  /** Somebody works on these: they have to be confirmed. */
  active: TaskRef[]
  notes: string[]
  problems: string[]
  /** The source keeps a copy of the whole board from before. */
  copy?: boolean
}

/** What is wrong with settings, at which key; "" for the whole. */
export interface SettingsFault {
  key: string
  message: string
}

/** The settings file of a board, which is JSON. */
export interface BoardSettings {
  file: string
  /** null where `withheld` or `error` says why it is not shown. */
  text: string | null
  withheld: string | null
  revision: string
  error: SettingsFault | null
  /** The keys that cannot be changed now, with the reason. */
  fixed: Record<string, string>
}

/** What became of a ticket when a session was started from it. */
export interface StartedMove {
  moved: boolean
  status?: string
  /** No answer came, so it may have been moved. */
  unsure?: boolean
  why?: string
}

// --- Tickets; these routes exist only with tasks on ---

const inBoard = ({ project, id }: BoardAt) => ({ project, board: id })
/** A write sends the origin that its board was read with, and never a newer one: see lib/tasks/origins. */
const toWrite = (board: BoardRead) => ({ ...inBoard(board), origin: board.origin })
const at = (board: BoardAt, more: Record<string, string> = {}) => new URLSearchParams({ ...inBoard(board), ...more }).toString()

/** The ids of what was sent and not answered yet, by what was sent. */
const unanswered = new Map<string, string>()

/** Sends what must not happen twice. Without an answer of the daemon the same is sent with the same id again,
 *  and gets that answer. */
async function once<T>(path: string, body: object): Promise<T> {
  const sent = path + JSON.stringify(body)
  const operation = unanswered.get(sent) ?? randomId()
  unanswered.set(sent, operation)
  try {
    const answer = await change<T>('POST', path, { ...body, operation })
    unanswered.delete(sent)
    return answer
  } catch (failure) {
    // The daemon said what happened: sending it again is the user's new wish.
    if (failure instanceof APIError && failure.body.error) unanswered.delete(sent)
    throw failure
  }
}

/** The projects that have tickets. No source is asked. */
export async function getTaskProjects(): Promise<TaskProject[]> {
  const { projects } = await get<{ projects: (TaskProject & { origin: string })[] }>('/tasks/projects')
  tellProjects(projects)
  return projects
}

/** The source of a project's tickets and what each of its boards can do. */
export async function getTaskBoards(project: string): Promise<TaskBoards> {
  const told = await get<TaskBoards & { origin: string }>(`/tasks?${new URLSearchParams({ project })}`)
  tellBoards(project, told.origin, told.boards)
  return { ...told, boards: told.boards.map((board) => ({ ...board, project })) }
}

/** The tickets of a board. `fresh` asks the source again, and waits for it. */
export function getTasks({ board, closed, q }: TaskQuery, fresh = false): Promise<TaskListing> {
  return get(`/tasks/tickets?${at(board, { ...(closed && { closed: 'true' }), ...(q && { q }), ...(fresh && { fresh: 'true' }) })}`)
}

export function getTask(board: BoardAt, key: string): Promise<TaskDetail> {
  return get(`/tasks/ticket?${at(board, { key })}`)
}

export function getTaskHistory(board: BoardAt, key: string): Promise<TaskHistory> {
  return get(`/tasks/history?${at(board, { key })}`)
}

export function createTask(board: BoardRead, fields: Record<string, string[]>): Promise<TaskMade> {
  return watched(board.project, once('/tasks/create', { ...toWrite(board), fields }))
}

/** `confirmed` are the keys that may be changed although somebody works on them. */
export async function changeTasks(board: BoardRead, changes: TaskChange[], confirmed: string[] = []): Promise<TaskOutcome[]> {
  return (await watched(board.project, change<{ outcomes: TaskOutcome[] }>('POST', '/tasks/change', { ...toWrite(board), changes, confirmed }))).outcomes
}

/** What the plan would do. Nothing changes. */
export function lookTasks(board: BoardAt, plan: TaskPlan): Promise<TaskLook> {
  return change('POST', '/tasks/look', { ...inBoard(board), ...plan })
}

/** Does what the look with this code told. If the board has changed since, it only looks again. */
export function applyTasks(board: BoardRead, plan: TaskPlan, code: string, confirmed: string[] = []): Promise<TaskLook> {
  return watched(board.project, change('POST', '/tasks/apply', { ...toWrite(board), ...plan, code, confirmed }))
}

export async function commentTask(board: BoardRead, key: string, text: string): Promise<void> {
  await watched(board.project, once('/tasks/comment', { ...toWrite(board), key, text }))
}

/** Tells that a session was started from the ticket, which a setting then moves. */
export function startedTask(board: BoardRead, key: string): Promise<StartedMove> {
  return watched(board.project, change('POST', '/tasks/started', { ...toWrite(board), key }))
}

export function getTaskSettings(board: BoardAt): Promise<BoardSettings> {
  return get(`/tasks/settings?${at(board)}`)
}

/** Rejects with what is wrong, and writes nothing. */
export async function checkTaskSettings(board: BoardRead, text: string, revision: string): Promise<void> {
  await watched(board.project, change('POST', '/tasks/settings/check', { ...toWrite(board), text, revision }))
}

/** Gives the new revision. */
export function saveTaskSettings(board: BoardRead, text: string, revision: string): Promise<{ revision: string }> {
  return watched(board.project, change('PUT', '/tasks/settings', { ...toWrite(board), text, revision }))
}

/** Says which ticket the session is about, or that it is about none. */
export async function linkSession(id: string, ticket: TicketAt | null): Promise<Session> {
  const sent = change<{ session: Session }>('PATCH', sessionPath(id), { ticket: ticket ?? { key: '' } })
  return (await (ticket ? watched(ticket.project, sent) : sent)).session
}
