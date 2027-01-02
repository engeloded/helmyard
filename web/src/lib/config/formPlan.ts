import { joinCommand } from '@/lib/commandLine'
import type { ConfigField, ConfigSecret, ConfigSettings, NtfySettings } from '@/api/types'
import { NAMED, type Named, type Value } from './configText'
import { sectionOfKey, SECTIONS, type SectionId } from './sections'
import { wordOf } from './words'

// How the form arranges the keys that the daemon describes. A key that is not named here still has
// a place, so that the form has every key of a newer daemon.

const LABELS: Record<string, string> = {
  'agents.*.harness': 'Program',
  'agents.*.base_url': 'Provider address',
  'agents.*.api_key': 'Provider key',
  permissions: 'Permission mode',
  'projects.*.folders': 'More folders',
  'projects.*.tasks.my_tickets': 'Your tickets',
  'projects.*.tasks.ticket_pattern': 'Ticket pattern',
  'projects.*.tasks.mode': 'Tickets from',
  'projects.*.tasks.site': 'Jira site',
  'projects.*.tasks.cloud_id': 'Cloud ID',
  'projects.*.tasks.token': 'Jira token',
  'projects.*.tasks.email': 'Jira email',
  'projects.*.tasks.boards': 'Boards beside your tickets',
  'projects.*.tasks.write': 'Change tickets from here',
  'projects.*.tasks.start_moves_ticket': 'Starting moves the ticket',
  'actions.*.label': 'Button text',
  'actions.*.for.type': 'For ticket types',
  'actions.*.for.project': 'For projects',
  'actions.*.for.label': 'For labels',
  'actions.*.for.status': 'For statuses',
  listen: 'Who can open SessionBay',
  allowed_origins: 'Other addresses',
  hook_folders: 'Folders outside the app',
  group_by: 'Group sessions by',
  'recovery.default': 'After a reboot',
  'recovery.prompt': 'Prompt to go on with',
  'recovery.helpers': 'Helpers after a reboot',
  'alerts.browser': 'Alerts in the open page',
  'alerts.phone': 'Web push',
  'alerts.hide_titles': 'Hide details in pop-ups',
  'alerts.seen_within_minutes': 'Seen needs input within (minutes)',
  'alerts.ntfy.enabled': 'Alerts through ntfy',
  'alerts.ntfy.server': 'Server',
  'alerts.ntfy.topic': 'Topic',
  'alerts.ntfy.token_env': 'Token variable',
  'alerts.ntfy.include_text': 'Include what the agent said',
  'alerts.ntfy.priority.needs_you': 'Priority: needs you',
  'alerts.ntfy.priority.finished': 'Priority: finished',
  'alerts.ntfy.priority.limit': 'Priority: usage limit',
  public_url: 'Address in links',
  'updates.check': 'Look for new releases',
  'updates.codex': 'Codex update check',
  'terminal.view': 'Terminal in the browser',
  'terminal.history_limit': 'Lines of history',
  'terminal.agent_screen': 'Screen of the agents',
}

export function labelOf(path: string): string {
  if (LABELS[path]) return LABELS[path]
  const words = path.split('.').at(-1)!.replaceAll('_', ' ')
  return words[0].toUpperCase() + words.slice(1)
}

/** One key, or the entries that the user names, with the fields of each. */
export type Part = { kind: 'field'; field: ConfigField } | { kind: 'entries'; group: Named; about: ConfigField; fields: ConfigField[] }

/** The keys of a prompt for each harness are shown by the prompt itself. */
const shown = (field: ConfigField, all: ConfigField[]) =>
  field.type !== 'group' && !all.some((other) => other.type === 'prompt' && field.path.startsWith(other.path + '.'))

export interface Card {
  title: string
  parts: Part[]
}

/** The cards of each section. A key that this version does not know is under More. */
export function planOf(fields: ConfigField[]): Record<SectionId, Card[]> {
  const partsOf = (inside: ConfigField[]): Part[] =>
    inside.flatMap((field): Part[] => {
      const group = NAMED.find((name) => name === field.path)
      if (group) return [{ kind: 'entries', group, about: field, fields: fields.filter((f) => f.path.startsWith(`${group}.*.`) && shown(f, fields)) }]
      return !field.path.includes('*') && shown(field, fields) ? [{ kind: 'field', field }] : []
    })
  const isIn = (field: ConfigField, key: string) => field.path === key || field.path.startsWith(key + '.')
  const known = SECTIONS.flatMap(({ groups }) => groups.flatMap(({ keys }) => keys))
  const isNew = (field: ConfigField) => !known.some((key) => isIn(field, key))
  const cardsOf = ({ id, groups }: (typeof SECTIONS)[number]): Card[] =>
    [
      ...groups.map(({ title, keys }) => ({ title, parts: partsOf(keys.flatMap((key) => fields.filter((f) => isIn(f, key) && sectionOfKey(f.path) === id))) })),
      { title: 'More', parts: partsOf(fields.filter((field) => isNew(field) && sectionOfKey(field.path) === id)) },
    ].filter(({ parts }) => parts.length > 0)
  return Object.fromEntries(SECTIONS.map((section) => [section.id, cardsOf(section)])) as Record<SectionId, Card[]>
}

/** A new entry, with what it needs to be valid. */
export function freshEntry(group: Named, name: string): Map<string, Value> {
  if (group === 'agents') return new Map([['harness', name.includes('codex') ? 'codex' : 'claude']])
  return new Map([group === 'projects' ? ['folder', '~/'] : ['label', name]])
}

/** Why an entry cannot have this name, "" when it can. */
export function wrongName(group: Named, name: string, taken: Iterable<string>): string {
  if ([...taken].includes(name)) return 'There is one of that name.'
  if (group === 'projects') return /^\S+$/.test(name) ? '' : 'The part of the ticket keys before the number, such as PROJ.'
  return /^[a-z0-9][a-z0-9_-]{0,63}$/.test(name) ? '' : 'A name is of a-z, 0-9, _ and -, and starts with a letter or digit.'
}

export interface Power {
  what: string
  is: string
}

const secret = (what: string, from: ConfigSecret | null): Power[] => {
  if (!from) return []
  if (from.command) return [{ what: `${what} is read by`, is: joinCommand(from.command) }]
  return [{ what: `${what} is read from`, is: from.file ?? `the variable ${from.env}` }]
}

const ntfyPowers = (ntfy: NtfySettings | undefined): Power[] => {
  if (!ntfy?.enabled) return []
  return [
    { what: ntfy.include_text ? 'Alerts, with what the agents say, are sent to' : 'Alerts are sent to', is: `${ntfy.server}/${ntfy.topic}` },
    ...(ntfy.token_env ? [{ what: 'The ntfy token is read from', is: `the variable ${ntfy.token_env}` }] : []),
  ]
}

/** What the settings let run or reach, as lines to compare. */
export function powersOf(settings: ConfigSettings | null): Power[] {
  if (!settings) return []
  return [
    ...settings.agents.flatMap((agent) => [
      { what: `Agent ${agent.name} runs`, is: joinCommand(agent.command) },
      ...(agent.base_url ? [{ what: `Agent ${agent.name} talks to`, is: agent.base_url }] : []),
      ...secret(`The key of agent ${agent.name}`, agent.api_key),
    ]),
    { what: 'A shell session runs', is: settings.shell.join(' ') },
    ...(settings.projects ?? []).flatMap(({ name, tasks }) => [
      ...secret(`The Jira token of ${name}`, tasks.token),
      ...(tasks.write && tasks.mode !== 'off' ? [{ what: `Tickets of ${name} can be changed in`, is: wordOf(tasks.mode) }] : []),
    ]),
    { what: 'Agents work with the permission mode', is: settings.permissions },
    ...ntfyPowers(settings.alerts?.ntfy),
    ...(settings.listen ? [{ what: 'The app is served at', is: settings.listen }] : []),
    ...settings.allowed_origins.map((origin) => ({ what: 'Browsers reach the app from', is: origin })),
  ]
}

/** What is in the new settings and not in the old. */
export function newPowers(before: ConfigSettings | null, after: ConfigSettings | null): Power[] {
  const had = new Set(powersOf(before).map(({ what, is }) => `${what}\n${is}`))
  return powersOf(after).filter(({ what, is }) => !had.has(`${what}\n${is}`))
}
