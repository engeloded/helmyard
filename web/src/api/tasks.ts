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
  kind: 'choice' | 'line' | 'text' | 'list' | 'tickets'
  values: string[]
  change: boolean
  bulk: boolean
  new: boolean
  required: boolean
  default?: string
}

/** A board of a project. Two projects can have a board of the same name. */
export interface BoardAt {
  project: string
  id: string
}

export interface TaskBoard extends BoardAt {
  name: string
  /** The source's word for a ticket that holds others. */
  parent: string
  statuses: TaskStatus[]
  fields: TaskField[]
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
  /** It has settings of its own, with a page for them. */
  settings?: boolean
}

/** A ticket, as a session is linked to it. */
export interface TicketAt {
  project: string
  board: string
  key: string
}

/** A project with tickets. */
export interface TaskProject {
  name: string
  folder: string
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
