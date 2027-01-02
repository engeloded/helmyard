import type { ConfigField } from '@/api/types'
import { valueAt, type Group, type Value } from './configText'

// What a feature's own choice decides: its other settings are shown only while they count. Hiding
// one changes nothing in the file, so the page says what the file still keeps.

/** A root that is not in the config file: whether an agent has the hooks. */
export const HOOKS = 'hooks'

interface Rule {
  /** Keys, or the first parts of keys. */
  keys: string[]
  root: string
  counts: (root: Value | undefined) => boolean
  /** Another choice that is enough by itself. */
  or?: { root: string; counts: (root: Value | undefined) => boolean }
}

const isOn = (root: Value | undefined) => root === true
const isJira = (mode: Value | undefined) => mode === 'jira'
const isBuiltin = (mode: Value | undefined) => mode === 'builtin'
const isElsewhere = (mode: Value | undefined) => mode === 'jira' || mode === 'github'
/** The `tasks.mode` of each project. */
const modesOf = (projects: Value | undefined) => (projects instanceof Map ? [...projects.values()].map((one) => (one instanceof Map ? valueAt(one, ['tasks', 'mode']) : undefined)) : [])
const anyHasTickets = (projects: Value | undefined) => modesOf(projects).some((mode) => mode != null && mode !== 'off')
export const anyHasJira = (projects: Value | undefined) => modesOf(projects).some(isJira)
/** Whether a project has boards with settings of their own. */
export const anyHasBoards = (projects: Value | undefined) => modesOf(projects).some(isBuiltin)

const goesOn = (setting: Value | undefined) => setting === 'continue'
const anyGoesOn = (actions: Value | undefined) => actions instanceof Map && [...actions.values()].some((one) => one instanceof Map && goesOn(one.get('after_reboot')))

const RULES: Rule[] = [
  { keys: ['recovery.prompt'], root: 'recovery.default', counts: goesOn, or: { root: 'actions', counts: anyGoesOn } },
  { keys: ['site', 'cloud_id', 'email', 'token', 'my_tickets'].map((key) => `projects.*.tasks.${key}`), root: 'projects.*.tasks.mode', counts: isJira },
  { keys: ['projects.*.tasks.boards', 'projects.*.tasks.write'], root: 'projects.*.tasks.mode', counts: isElsewhere },
  { keys: ['projects.*.tasks.ticket_pattern'], root: 'projects.*.tasks.mode', counts: (mode) => isElsewhere(mode) || isBuiltin(mode) },
  // Issues of GitHub have no status that it could set.
  { keys: ['projects.*.tasks.start_moves_ticket'], root: 'projects.*.tasks.mode', counts: (mode) => isJira(mode) || isBuiltin(mode) },
  { keys: ['actions'], root: 'projects', counts: anyHasTickets },
  { keys: ['ticket_pattern'], root: 'group_by', counts: (by) => Array.isArray(by) && (by.includes('ticket') || by.includes('epic')), or: { root: 'projects', counts: anyHasTickets } },
  { keys: ['alerts.hide_titles'], root: 'alerts.phone', counts: isOn },
  {
    keys: ['alerts.ntfy.server', 'alerts.ntfy.topic', 'alerts.ntfy.include_text', 'alerts.ntfy.token_env', 'alerts.ntfy.priority', 'public_url'],
    root: 'alerts.ntfy.enabled', counts: isOn,
  },
  { keys: ['hook_folders'], root: HOOKS, counts: isOn },
]

const isIn = (path: string, key: string) => path === key || path.startsWith(key + '.')

const ruleOf = (path: string) => RULES.find(({ keys }) => keys.some((key) => isIn(path, key)))

export interface Where {
  root: Group
  fields: ConfigField[]
  hasHooks: boolean
  /** The entry that stands for the * of a path. */
  entry?: string
}

const keysOf = (path: string, entry?: string) => path.split('.').map((key) => (key === '*' && entry !== undefined ? entry : key))

/** What holds: the file's value, or else the default. */
const effective = (path: string, { root, fields, entry }: Where) => valueAt(root, keysOf(path, entry)) ?? fields.find((field) => field.path === path)?.default

/** Whether the setting has any effect as things are chosen. */
export function counts(path: string, where: Where): boolean {
  const rule = ruleOf(path)
  if (!rule) return true
  const holds = (one: Pick<Rule, 'root' | 'counts'>) => one.counts(one.root === HOOKS ? where.hasHooks : (effective(one.root, where) as Value | undefined))
  return holds(rule) || (rule.or !== undefined && holds(rule.or))
}

export const rootOf = (path: string) => ruleOf(path)?.root

/** Whether the file has something at the path. */
export const isKept = (path: string, { root, entry }: Where) => valueAt(root, keysOf(path, entry)) !== undefined
