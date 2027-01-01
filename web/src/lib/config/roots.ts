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
const isElsewhere = (mode: Value | undefined) => mode === 'jira' || mode === 'github'
const hasTickets = (mode: Value | undefined) => mode !== undefined && mode !== 'off'

const goesOn = (setting: Value | undefined) => setting === 'continue'
const anyGoesOn = (actions: Value | undefined) => actions instanceof Map && [...actions.values()].some((one) => one instanceof Map && goesOn(one.get('after_reboot')))

const RULES: Rule[] = [
  { keys: ['recovery.prompt'], root: 'recovery.default', counts: goesOn, or: { root: 'actions', counts: anyGoesOn } },
  { keys: ['tasks.site', 'tasks.cloud_id', 'tasks.email', 'tasks.token', 'tasks.my_tickets'], root: 'tasks.mode', counts: isJira },
  { keys: ['tasks.boards', 'tasks.write'], root: 'tasks.mode', counts: isElsewhere },
  { keys: ['actions', 'tasks.start_moves_ticket'], root: 'tasks.mode', counts: hasTickets },
  { keys: ['ticket_pattern'], root: 'group_by', counts: (by) => Array.isArray(by) && (by.includes('ticket') || by.includes('epic')), or: { root: 'tasks.mode', counts: hasTickets } },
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
}

/** What holds: the file's value, or else the default. */
const effective = (path: string, { root, fields }: Where) => valueAt(root, path.split('.')) ?? fields.find((field) => field.path === path)?.default

/** Whether the setting has any effect as things are chosen. */
export function counts(path: string, where: Where): boolean {
  const rule = ruleOf(path)
  if (!rule) return true
  const holds = (one: Pick<Rule, 'root' | 'counts'>) => one.counts(one.root === HOOKS ? where.hasHooks : (effective(one.root, where) as Value | undefined))
  return holds(rule) || (rule.or !== undefined && holds(rule.or))
}

export const rootOf = (path: string) => ruleOf(path)?.root

/** Whether the file has something at the path. */
export const isKept = (path: string, { root }: Where) => valueAt(root, path.split('.')) !== undefined
