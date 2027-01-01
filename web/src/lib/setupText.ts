import type { SetupInfo, SetupSettings } from '@/api/setup'
import type { ConfigField, ConfigSecret, Harness, Recovery } from '@/api/types'
import { joinCommand } from './commandLine'
import { readConfig, same, setValue, valueAt, type Value } from './config/configText'
import { labelOf, wrongName } from './config/formPlan'
import { wordOf } from './config/words'
import { isPort, readListen, writeListen, type Listen } from './listen'

export type TasksMode = SetupSettings['tasks']['mode']

/** What the user chooses in the setup. */
export interface Draft {
  /** The words of the command. */
  shell: string[]
  /** One more agent, run by a wrapper. As the default it takes the place of defaultAgent, under
   *  whatever name it gets. */
  wrapper: { name: string; harness: Harness; command: string[]; isDefault: boolean } | null
  defaultAgent: string
  permissions: string
  browser: boolean
  phone: boolean
  /** Whether a pop-up of web push says only that a session needs you. */
  hideDetails: boolean
  updateCheck: boolean
  palette: string
  projects: { name: string; folder: string }[]
  /** Where tickets come from. token says where the one of Jira is, as the file does. */
  tasks: { mode: TasksMode; site: string; cloudId: string; email: string; token: Value | undefined }
  listen: Listen
  ntfy: { enabled: boolean; server: string; topic: string; tokenEnv: string; includeText: boolean }
  publicUrl: string
  /** Whether sessions of Codex skip its update check, as they do by default. */
  codexSkipsUpdates: boolean
  /** What happens to sessions after a reboot, and what one that is to go on is asked. */
  recovery: Recovery
  prompt: string
  defaultPrompt: string
}

/** The agent to preselect. Unless the file names one, it is one that this machine has. */
export function defaultFor({ agents, default_agent }: SetupSettings, info: SetupInfo, text: string): string {
  if (valueAt(readConfig(text), ['default_agent']) !== undefined) return default_agent
  const isMissing = ({ harness, command }: SetupSettings['agents'][number]) =>
    // Another program than the usual one was not looked for.
    command.length <= 1 && (command[0] ?? harness) === harness && info.agents.some((one) => one.harness === harness && one.program === '')
  const chosen = agents.find((agent) => agent.name === default_agent)
  return chosen && isMissing(chosen) ? (agents.find((agent) => !isMissing(agent))?.name ?? default_agent) : default_agent
}

export const draftOf = (settings: SetupSettings, fields: ConfigField[], defaultAgent = settings.default_agent): Draft => ({
  shell: settings.shell,
  wrapper: null,
  defaultAgent,
  permissions: settings.permissions,
  browser: settings.alerts.browser,
  phone: settings.alerts.phone,
  hideDetails: settings.alerts.hide_titles,
  updateCheck: settings.updates.check,
  palette: settings.theme.palette,
  projects: settings.projects,
  tasks: tasksOf(settings),
  listen: readListen(settings.listen),
  ntfy: ntfyOf(settings),
  publicUrl: settings.public_url,
  codexSkipsUpdates: !settings.updates.codex,
  recovery: settings.recovery.default,
  prompt: settings.recovery.prompt,
  defaultPrompt: String(fields.find(({ path }) => path === 'recovery.prompt')?.default ?? ''),
})

/** A secret's place as the file has it. */
const placeOf = (secret: ConfigSecret | null): Value | undefined => {
  const [entry] = Object.entries(secret ?? {})
  return entry && new Map<string, Value>([entry])
}

const tasksOf = ({ tasks }: SetupSettings): Draft['tasks'] => ({ mode: tasks.mode, site: tasks.site, cloudId: tasks.cloud_id, email: tasks.email, token: placeOf(tasks.token) })

const inWords = (place: Value | undefined): string => {
  const [kind, where] = place instanceof Map ? ([...place][0] ?? []) : []
  if (kind === 'command') return `read by ${joinCommand(where as string[])}`
  return kind === 'env' ? `in the variable ${String(where)}` : `in the file ${String(where)}`
}

const ntfyOf = ({ alerts: { ntfy } }: SetupSettings): Draft['ntfy'] => ({
  enabled: ntfy.enabled,
  server: ntfy.server,
  topic: ntfy.topic,
  tokenEnv: ntfy.token_env,
  includeText: ntfy.include_text,
})

/** The flag that allows each source of tickets. */
const FLAGS: Record<TasksMode, string | null> = { off: null, jira: 'jira', github: 'github', builtin: 'tasks' }
/** The shape of a Jira project's key. */
const PROJECT = /^[A-Z][A-Z0-9_]{1,99}$/

/** Writes where tickets come from. Nothing that the user leaves is deleted but its flag, so that going back is easy. */
function applyTasks(text: string, settings: SetupSettings, tasks: Draft['tasks']): { text: string; changes: Change[] } {
  let next = text
  const changes: Change[] = []
  const old = tasksOf(settings)
  const put = (key: string, what: string, value: Value | undefined, is: string) => {
    next = setValue(next, ['tasks', key], value)
    changes.push({ what, is })
  }
  const isNew = tasks.mode !== old.mode
  if (isNew) {
    // The flag of Helmyard Tasks alone keeps its boards published, so "No tasks" turns it off whatever was left.
    const left = new Set([FLAGS[old.mode], tasks.mode === 'off' ? FLAGS.builtin : null])
    for (const flag of left) {
      if (flag && valueAt(readConfig(text), ['experimental', flag]) === true) next = setValue(next, ['experimental', flag], false)
    }
    const flag = FLAGS[tasks.mode]
    if (flag) next = setValue(next, ['experimental', flag], true)
    put('mode', labelOf('tasks.mode'), tasks.mode, tasks.mode === 'off' ? 'nowhere' : wordOf(tasks.mode))
  }
  if (tasks.mode !== 'jira') return { text: next, changes }
  for (const [key, was, now] of [['site', old.site, tasks.site], ['email', old.email, tasks.email], ['cloud_id', old.cloudId, tasks.cloudId]]) {
    if (now !== was) put(key, labelOf(`tasks.${key}`), now || undefined, now || 'none')
  }
  if (!same(tasks.token, old.token)) put('token', 'The Jira token is', tasks.token, inWords(tasks.token))
  if (isNew) {
    // Repositories of GitHub would make the file invalid.
    const boards = settings.tasks.boards.filter((board) => PROJECT.test(board))
    if (boards.length < settings.tasks.boards.length) put('boards', labelOf('tasks.boards'), boards.length > 0 ? boards : undefined, boards.join(', ') || 'none')
    if (settings.tasks.write) changes.push({ what: 'Tickets can be changed in', is: wordOf('jira') })
  }
  return { text: next, changes }
}

export interface Change {
  what: string
  is: string
}

/** The text with what the user chose, and each change in words. What stays as it was is not
 *  written, so that a default remains one. */
export function applyDraft(text: string, settings: SetupSettings, draft: Draft, info: SetupInfo): { text: string; changes: Change[] } {
  let next = text
  const changes: Change[] = []
  const { wrapper, shell } = draft
  if (wrapper) {
    // The first agent of a file replaces the ones that are there without any, so these are written too.
    if (valueAt(readConfig(text), ['agents']) === undefined) {
      for (const { name, harness } of settings.agents) next = setValue(next, ['agents', name, 'harness'], harness)
    }
    next = setValue(next, ['agents', wrapper.name, 'harness'], wrapper.harness)
    next = setValue(next, ['agents', wrapper.name, 'command'], wrapper.command)
    changes.push({ what: `The agent ${wrapper.name} runs`, is: joinCommand(wrapper.command) })
  }
  for (const { name, folder } of draft.projects) {
    if (name === '' || folder === '' || settings.projects.some((old) => old.name === name && old.folder === folder)) continue
    next = setValue(next, ['projects', name, 'folder'], folder)
    changes.push({ what: `Tickets of ${name} open in`, is: folder })
  }
  const tickets = applyTasks(next, settings, draft.tasks)
  next = tickets.text
  changes.push(...tickets.changes)
  const listen = writeListen(draft.listen)
  if (info.listen.by === '' && listen !== settings.listen) {
    next = setValue(next, ['listen'], listen)
    changes.push({ what: 'Helmyard is served at', is: listen })
  }
  const was = ntfyOf(settings)
  const put = (path: string[], what: string, value: string | boolean, is = String(value)) => {
    next = setValue(next, path, value === '' ? undefined : value)
    changes.push({ what, is })
  }
  const ntfy = (key: string, what: string, value: string | boolean, old: string | boolean, is?: string) => {
    if (value !== old) put(['alerts', 'ntfy', key], what, value, is)
  }
  ntfy('enabled', 'Alerts through ntfy', draft.ntfy.enabled, was.enabled, draft.ntfy.enabled ? 'on' : 'off')
  if (draft.ntfy.enabled) {
    ntfy('server', 'The ntfy server', draft.ntfy.server, was.server, draft.ntfy.server || 'https://ntfy.sh')
    ntfy('topic', 'The ntfy topic', draft.ntfy.topic, was.topic)
    ntfy('token_env', 'The ntfy token is in the variable', draft.ntfy.tokenEnv, was.tokenEnv, draft.ntfy.tokenEnv || 'none')
    ntfy('include_text', 'What the agent said goes to the ntfy server', draft.ntfy.includeText, was.includeText, draft.ntfy.includeText ? 'yes' : 'no')
    if (draft.publicUrl !== settings.public_url) put(['public_url'], 'Links in alerts open', draft.publicUrl, draft.publicUrl || 'the default address')
  }
  const choose = (path: string, value: Value, old: Value, is: string) => {
    if (value !== old) put(path.split('.'), labelOf(path), value as string | boolean, is)
  }
  const onOff = (value: boolean) => (value ? 'on' : 'off')
  const defaultAgent = wrapper?.isDefault ? wrapper.name : draft.defaultAgent
  choose('default_agent', defaultAgent, settings.default_agent, defaultAgent)
  choose('permissions', draft.permissions, settings.permissions, wordOf(draft.permissions, 'permissions'))
  choose('alerts.browser', draft.browser, settings.alerts.browser, onOff(draft.browser))
  choose('alerts.phone', draft.phone, settings.alerts.phone, onOff(draft.phone))
  choose('alerts.hide_titles', draft.hideDetails, settings.alerts.hide_titles, onOff(draft.hideDetails))
  choose('updates.check', draft.updateCheck, settings.updates.check, onOff(draft.updateCheck))
  choose('theme.palette', draft.palette, settings.theme.palette, wordOf(draft.palette))
  if (shell.length > 0 && shell.join('\n') !== settings.shell.join('\n')) {
    next = setValue(next, ['shell'], shell)
    changes.push({ what: 'A shell session runs', is: joinCommand(shell) })
  }
  const codex = !draft.codexSkipsUpdates
  if (codex !== settings.updates.codex) {
    put(['updates', 'codex'], 'The update check of Codex in sessions Helmyard starts', codex, codex ? 'kept' : 'skipped')
  }
  if (draft.recovery !== settings.recovery.default) {
    put(['recovery', 'default'], 'After a reboot', draft.recovery, wordOf(draft.recovery))
  }
  // An empty prompt means the default, which stays out of the file.
  const prompt = draft.prompt.trim() || draft.defaultPrompt
  if (draft.recovery === 'continue' && prompt !== settings.recovery.prompt) {
    put(['recovery', 'prompt'], 'The prompt to go on with', prompt === draft.defaultPrompt ? '' : prompt, prompt)
  }
  return { text: next, changes }
}

/** A wrapper was added and nothing of it is filled in yet. That is no mistake to point at. */
export const isWrapperEmpty = ({ wrapper }: Draft) => wrapper !== null && wrapper.name === '' && wrapper.command.length === 0

/** Jira was chosen and nothing of it is filled in yet, which is no mistake either. */
export const isJiraEmpty = ({ tasks }: Draft) => tasks.mode === 'jira' && !tasks.site && !tasks.email && !tasks.token

/** Why the draft cannot be used, "" when it can. The daemon checks the rest. */
export function wrongDraft({ projects, listen, ntfy, wrapper, tasks }: Draft, agents: string[]): string {
  if (wrapper) {
    const wrong = wrongName('agents', wrapper.name, agents)
    if (wrong) return `The wrapper: ${wrong}`
    if (!wrapper.command[0]) return 'The wrapper needs its command.'
  }
  if (tasks.mode === 'jira' && !(tasks.site && tasks.email && tasks.token)) return 'Jira needs its site, your email and where the token is.'
  if (ntfy.enabled && ntfy.topic === '') return 'ntfy needs a topic.'
  if (!isPort(listen.port)) return 'The port is a number from 1 to 65535.'
  if (listen.host === '') return 'Enter the address to listen at.'
  if (projects.some(({ name, folder }) => (name === '') !== (folder === ''))) return 'Each project needs its key and its folder.'
  const names = projects.map(({ name }) => name).filter(Boolean)
  return new Set(names).size < names.length ? 'Two projects have the same key.' : ''
}
