import type { About, Session, SessionMessage, Snapshot } from '@/api/types'

// What another server sends is looked at before any page uses it: an object where a text belongs, or
// an id that no address can hold, would take down the whole page and not only its own rows. Fields
// that are not known here are fine, since a newer Helmyard can have more.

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

const HARNESS = oneOf('claude', 'codex', 'shell')
const STATE = oneOf('pending', 'running', 'stopping', 'dead')
const OUTCOMES = ['finished', 'crashed', 'stopped', 'lost', 'rebooted', 'not_started']

const SESSION: Record<string, Check> = {
  id, name: text, label: maybe(text), agent: text, harness: HARNESS, model: text, effort: maybe(text),
  permission_mode: oneOf('', 'ask', 'accept_edits', 'plan', 'auto', 'yolo'), cwd: text, tmux_session: text, attach_command: text,
  session_id: text, state: STATE, agent_exited: flag, exit_code: maybe(number), resumable: flag, ticket_key: maybe(text), group_name: maybe(text),
  group_key: text, parent_id: maybe(id), action: maybe(text), recovery: maybe(text), created_at: time, updated_at: time,
}

const message = shape({
  id, kind: oneOf('message', 'notice'), to: id, from: maybe(id), from_name: maybe(text),
  state: oneOf('waiting', 'typing', 'delivered', 'unclear', 'refused', 'expired', 'cancelled'), says: text, created_at: time, expires_at: time, text: maybe(text),
})

const live = shape({
  ...SESSION,
  helper_of: maybe(id), last_activity: maybe(time), mail: maybe(list(message)),
  latest: maybe(shape({ verb: maybe(oneOf('read', 'edit', 'run', 'search', 'fetch', 'agent', 'ask', 'other')), text })),
  paused: maybe(shape({ window: maybe(oneOf('five_hour', 'weekly')), until: maybe(time), since: time })),
})

const wait = shape({
  key: text, name: text, ledger_id: maybe(id), session_id: text, cwd: text, ticket_key: maybe(text), group_key: maybe(text),
  asks: oneOf('question', 'dialog', 'plan', 'message'), prompt: maybe(text), message: text, since: time, outside: flag, in_terminal: maybe(flag),
})

const group = shape({
  key: text, title: text, kind: oneOf('epic', 'ticket', 'name', 'parent_session', 'folder'), ticket_key: maybe(text), url: maybe(text),
  session_ids: list(id), live: number, needs_you: number, last_activity: orNull(time),
})

const progress = shape({
  session: maybe(id), group_key: text, title: maybe(text), steps: maybe(list(text)), current: maybe(number), status: maybe(text), blocker: maybe(text),
  links: maybe(list(shape({ label: text, url: text }))), updated_at: time,
})

const snapshot = shape({
  sessions: list(live), needs_you: list(wait), groups: list(group), progress: list(progress), recovery_count: number, unparseable_count: number, updated_at: time,
})

const related = shape({
  id, name: text, agent: text, harness: HARNESS, state: STATE, agent_exited: flag, created_at: time,
  end: maybe(shape({ outcome: oneOf(...OUTCOMES), exit_code: maybe(number), at: time })),
})

const happening = shape({
  at: time, what: oneOf(...OUTCOMES, 'started', 'resumed', 'asked', 'turn_ended', 'undelivered', 'paused'), session_id: maybe(id), name: text,
  harness: maybe(HARNESS), exit_code: maybe(number), message: maybe(text),
})

const about = shape({
  timeline: list(happening), parent: maybe(related), helpers: list(related), same_work: list(related), nearby: list(related),
  ticket: maybe(shape({ key: text, title: maybe(text), url: maybe(text) })),
})

export const isSnapshot = (value: unknown): value is Snapshot => snapshot(value)
export const isSession = (value: unknown): value is Session => shape(SESSION)(value)
export const isMessage = (value: unknown): value is SessionMessage => message(value)
export const isAbout = (value: unknown): value is About => about(value)
