// The sections of the Settings. They stand apart from the form's own code, which reads YAML and is
// loaded with its page only: the router, the navigation and the command palette name them too.

import type { Harness } from '@/api/types'

export type SectionId = 'general' | 'keyboard' | 'agents' | 'projects' | 'notifications' | 'servers' | 'network' | 'remote' | 'file'

interface Section {
  id: SectionId
  title: string
  about: string
  /** Cards of the form, each with keys or the first parts of keys. */
  groups: { title: string; keys: string[] }[]
  /** What else a search finds it by. */
  words?: string
}

export const AGENT_HOOKS = 'agent-hooks'
export const HOOK_FOLDERS_CARD = 'Hook folders'

export const SECTIONS: Section[] = [
  {
    id: 'general', title: 'General', about: 'Look, terminal, grouping, reboots and updates', words: 'terminal tmux history scrollback screen palette theme sidebar editor vs code vscode update version release github pull requests gh prs',
    groups: [{ title: 'Look', keys: ['theme'] }, { title: 'Terminal', keys: ['terminal'] }, { title: 'Sessions', keys: ['group_by', 'ticket_pattern', 'recovery'] }, { title: 'Updates', keys: ['updates'] }],
  },
  { id: 'keyboard', title: 'Keyboard', about: 'The keys of every command', groups: [], words: 'shortcuts keys bindings hotkeys keybindings' },
  {
    id: 'agents', title: 'Agents', about: 'What SessionBay starts, and each agent’s own settings', words: 'hooks install approve folders codex update check skill',
    groups: [
      { title: 'Agents and shell', keys: ['agents', 'default_agent', 'permissions', 'shell'] },
      { title: 'Codex', keys: ['updates.codex'] },
      { title: HOOK_FOLDERS_CARD, keys: ['hook_folders'] },
    ],
  },
  {
    id: 'projects', title: 'Projects', about: 'Folders to start in', words: '',
    groups: [{ title: 'Projects', keys: ['projects'] }, { title: 'Tickets', keys: ['tasks'] }, { title: 'Ticket buttons', keys: ['actions'] }],
  },
  {
    id: 'notifications', title: 'Notifications', about: 'How you hear that an agent needs you', words: 'alerts push phone public url kinds questions finished mute pull requests review checks',
    groups: [
      { title: 'In the browser', keys: ['alerts.browser', 'alerts.phone', 'alerts.hide_titles'] },
      { title: 'Finished turns', keys: ['alerts.seen_within_minutes'] },
      { title: 'ntfy', keys: ['alerts.ntfy.enabled', 'alerts.ntfy.server', 'alerts.ntfy.topic', 'alerts.ntfy.include_text', 'public_url', 'alerts.ntfy.token_env', 'alerts.ntfy.priority'] },
    ],
  },
  { id: 'servers', title: 'Servers', about: 'Connect and manage other SessionBays', groups: [], words: 'connect ssh add remove' },
  { id: 'network', title: 'Network', about: 'Who can reach SessionBay, and where', groups: [{ title: 'Access', keys: ['listen', 'allowed_origins'] }], words: 'port address' },
  { id: 'remote', title: 'Remote access', about: 'Your phone or another computer, and who is logged in', words: 'devices logins log out phone computer browser connect address https qr code', groups: [] },
  { id: 'file', title: 'Config file', about: 'The same settings as text', groups: [], words: 'yaml' },
]

/** The place of the agents' own settings inside their section. */
export const OWN_SETTINGS = 'own-settings'

export const isSectionId = (word: string | undefined): word is SectionId => SECTIONS.some(({ id }) => id === word)

export const titleOf = (id: SectionId) => SECTIONS.find((section) => section.id === id)!.title

export const isSettingsPath = (pathname: string) => /^\/settings(?:\/|$)/.test(pathname)

/** The section that an address names, if any. */
export function sectionAt(pathname: string): SectionId | undefined {
  const word = isSettingsPath(pathname) ? pathname.split('/')[2] : undefined
  return isSectionId(word) ? word : undefined
}

/** The agent that an address names, whose own settings are shown. */
export function agentOf(search: object): Harness | undefined {
  const agent = 'agent' in search ? search.agent : undefined
  return agent === 'claude' || agent === 'codex' ? agent : undefined
}

/** Where the sections of the former one long page went, by the hash that they had. */
export const MOVED: Record<string, { section: SectionId; hash?: string }> = {
  'agents-and-shell': { section: 'agents' },
  hooks: { section: 'agents', hash: AGENT_HOOKS },
  tickets: { section: 'projects' },
  'ticket-buttons': { section: 'projects', hash: 'actions' },
  sessions: { section: 'general' },
  alerts: { section: 'notifications' },
  'look-and-access': { section: 'network' },
}

/** The section of a key of the config file. One that no section names is under General. */
export function sectionOfKey(path: string): SectionId {
  const exact = SECTIONS.find(({ groups }) => groups.some(({ keys }) => keys.includes(path)))
  if (exact) return exact.id
  const top = path.split('.')[0]
  return SECTIONS.find(({ groups }) => groups.some(({ keys }) => keys.some((key) => key.split('.')[0] === top)))?.id ?? 'general'
}
