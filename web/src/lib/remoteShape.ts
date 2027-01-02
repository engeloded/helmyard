import type { About, AgentModel, Agents, ConversationList, Folders, History, Session, SessionMessage, Snapshot } from '@/api/types'

// What another server sends is looked at before any page uses it: an object where a text belongs, or
// an id that no address can hold, would take down the whole page and not only its own rows. Fields
// that are not known here are fine, since a newer SessionBay can have more.

type Check = (value: unknown) => boolean

const text: Check = (value) => typeof value === 'string'
const flag: Check = (value) => typeof value === 'boolean'
const number: Check = (value) => typeof value === 'number' && Number.isFinite(value)
/** It becomes part of an address. */
const id: Check = (value) => typeof value === 'string' && /^\w[\w.:-]{0,199}$/.test(value)
const time: Check = (value) => typeof value === 'string' && !Number.isNaN(Date.parse(value))
const oneOf = (...words: string[]): Check => (value) => typeof value === 'string' && words.includes(value)
const maybe = (check: Check): Check => (value) => value === undefined || check(value)
const orNull = (check: Check): Check => (value) => value === null || check(value)
const list = (check: Check): Check => (value) => Array.isArray(value) && value.every(check)
const shape = (fields: Record<string, Check>): Check => {
  const checks = Object.entries(fields)
  return (value) => typeof value === 'object' && value !== null && !Array.isArray(value) && checks.every(([name, check]) => check((value as Record<string, unknown>)[name]))
}

const OUTCOMES = ['finished', 'crashed', 'stopped', 'lost', 'rebooted', 'not_started']

/** The words that this SessionBay knows for each thing. */
export const WORDS = {
  activity: ['needs_you', 'finished', 'working', 'idle'],
  harness: ['claude', 'codex', 'shell'],
  state: ['pending', 'running', 'stopping', 'dead'],
  outcome: OUTCOMES,
  happening: [...OUTCOMES, 'started', 'resumed', 'asked', 'turn_ended', 'undelivered', 'paused'],
  mode: ['', 'ask', 'accept_edits', 'plan', 'auto', 'yolo'],
  mail: ['message', 'notice'],
  mailState: ['waiting', 'typing', 'delivered', 'unclear', 'refused', 'expired', 'cancelled'],
  verb: ['read', 'edit', 'run', 'search', 'fetch', 'agent', 'ask', 'other'],
  window: ['five_hour', 'weekly'],
  asks: ['question', 'dialog', 'plan', 'message'],
  group: ['epic', 'ticket', 'name', 'parent_session', 'folder'],
} as const satisfies Record<string, readonly string[]>

const HARNESS = oneOf(...WORDS.harness)
const STATE = oneOf(...WORDS.state)

const SESSION: Record<string, Check> = {
  id, name: text, label: maybe(text), agent: text, harness: HARNESS, model: text, effort: maybe(text),
  permission_mode: oneOf(...WORDS.mode), cwd: text, tmux_session: text, attach_command: text,
  session_id: text, state: STATE, agent_exited: flag, exit_code: maybe(number), resumable: flag, restart_run_id: maybe(id), ticket_key: maybe(text), group_name: maybe(text),
  group_key: text, parent_id: maybe(id), action: maybe(text), recovery: maybe(text), temporary: maybe(flag), created_at: time, updated_at: time,
}

const message = shape({
  id, kind: oneOf(...WORDS.mail), to: id, from: maybe(id), from_name: maybe(text),
  state: oneOf(...WORDS.mailState), says: text, created_at: time, expires_at: time, text: maybe(text),
})

const live = shape({
  ...SESSION,
  project: maybe(text), board_project: maybe(text), helper_of: maybe(id), under: maybe(id), last_activity: maybe(time), mail: maybe(list(message)),
  latest: maybe(shape({ verb: maybe(oneOf(...WORDS.verb)), text })),
  paused: maybe(shape({ rate: maybe(flag), window: maybe(oneOf(...WORDS.window)), until: maybe(time), since: time })),
  activity: maybe(oneOf(...WORDS.activity)), activity_held: maybe(flag), left_running: maybe(flag), seen_end_key: maybe(text),
  quota: maybe(list(shape({ window: maybe(oneOf(...WORDS.window)), used_percent: number, until: maybe(time) }))),
})

const wait = shape({
  key: text, name: text, ledger_id: maybe(id), session_id: text, cwd: text, ticket_key: maybe(text), group_key: maybe(text),
  turn_key: maybe(text), asks: oneOf(...WORDS.asks), prompt: maybe(text), message: text, since: time, outside: flag, in_terminal: maybe(flag),
})

const group = shape({
  key: text, title: text, kind: oneOf(...WORDS.group), ticket_key: maybe(text), url: maybe(text),
  session_ids: list(id), live: number, needs_you: number, last_activity: orNull(time),
})

const progress = shape({
  session: maybe(id), group_key: text, title: maybe(text), steps: maybe(list(text)), current: maybe(number), status: maybe(text), blocker: maybe(text),
  links: maybe(list(shape({ label: text, url: text }))), updated_at: time,
})

const snapshot = shape({
  sessions: list(live), needs_you: list(wait), groups: list(group), progress: list(progress), recovery_count: number, unparseable_count: number, updated_at: time,
  projects: maybe(list(shape({ name: text, folder: text, folders: maybe(list(text)) }))),
})

const related = shape({
  id, name: text, agent: text, harness: HARNESS, state: STATE, agent_exited: flag, created_at: time,
  end: maybe(shape({ outcome: oneOf(...OUTCOMES), exit_code: maybe(number), at: time })),
})

const happening = shape({
  at: time, what: oneOf(...WORDS.happening), session_id: maybe(id), name: text,
  harness: maybe(HARNESS), exit_code: maybe(number), message: maybe(text),
})

const about = shape({
  timeline: list(happening), parent: maybe(related), started_by: maybe(list(related)), helpers: list(related), same_work: list(related), nearby: list(related),
  ticket: maybe(shape({ key: text, title: maybe(text), url: maybe(text) })),
})

const MODE = oneOf('ask', 'accept_edits', 'plan', 'auto', 'yolo')
const PROGRAM = oneOf('claude', 'codex')

const agents = shape({
  default: text, permission_mode: MODE, items: list(shape({ name: text, harness: PROGRAM, models: list(text), other_provider: maybe(flag) })),
  unavailable: maybe(list(shape({ name: text, harness: PROGRAM, reason: text }))), default_missing: maybe(text),
})

const models = list(shape({ id: text, name: text, description: maybe(text), runs: text, efforts: maybe(list(text)), restart: maybe(flag) }))

const folders = shape({ path: text, folders: list(shape({ name: text, git: maybe(flag) })), truncated: flag })

const conversations = shape({
  agent: text, more: flag, unread: number,
  items: list(shape({
    id, title: maybe(text), first: maybe(text), last: maybe(text), cwd: text, folder_gone: maybe(flag), branch: maybe(text), updated_at: time, open_elsewhere: maybe(flag),
    session: maybe(shape({ id, name: text, live: flag, keeps_mode: maybe(MODE) })),
  })),
})

const history = shape({
  page: number, limit: number, total: number,
  items: list(shape({ ...SESSION, end: maybe(shape({ outcome: oneOf(...OUTCOMES), exit_code: maybe(number), at: time })), last_message: maybe(text) })),
})

export const isHistory = (value: unknown): value is History => history(value)
export const isAgents = (value: unknown): value is Agents => agents(value)
export const isModels = (value: unknown): value is AgentModel[] => models(value)
export const isFolderChoices = (value: unknown): value is { folders: string[] } =>
  shape({ folders: list(text), details: maybe(list(shape({ path: text, last_used: maybe(time), project: maybe(text), worktree: maybe(flag), home: maybe(flag), unanswered: maybe(flag) }))) })(value)
export const isFolders = (value: unknown): value is Folders => folders(value)
export const isConversations = (value: unknown): value is ConversationList => conversations(value)
/** Of the home page's answer only where the projects are. */
export const isPlaces = (value: unknown): value is { projects: { folder: string }[] } => shape({ projects: list(shape({ folder: text })) })(value)
export const isSnapshot = (value: unknown): value is Snapshot => snapshot(value)
export const isSession = (value: unknown): value is Session => shape(SESSION)(value)
export const isMessage = (value: unknown): value is SessionMessage => message(value)
export const isAbout = (value: unknown): value is About => about(value)

export const isUpdate = shape({
  current: text, by_hand: maybe(text), error: maybe(text), offer: maybe(shape({ version: text, notes: text })),
  job: maybe(shape({ from: text, to: text, phase: oneOf('downloading', 'installing', 'going_back', 'done', 'went_back', 'failed'), error: maybe(text), running: flag })),
})
