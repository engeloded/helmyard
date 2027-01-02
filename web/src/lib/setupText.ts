import type { ProjectTasks, SetupInfo, SetupSettings } from '@/api/setup'
import type { ConfigField, ConfigSecret, Harness, Recovery } from '@/api/types'
import { joinCommand } from './commandLine'
import { readConfig, same, setValue, valueAt, type Value } from './config/configText'
import { labelOf, wrongName } from './config/formPlan'
import { wordOf } from './config/words'
import { isPort, readListen, writeListen, type Listen } from './listen'

export type TasksMode = ProjectTasks['mode']

/** Where a project's tickets come from. token says where the one of Jira is, as the file does. */
export interface TasksChoice {
  mode: TasksMode
  site: string
  cloudId: string
  email: string
  token: Value | undefined
  /** The login as it was entered, with the site that it is for. It stays while another site is typed. */
  login?: Pick<TasksChoice, 'site' | 'token' | 'cloudId'>
}

export const NO_TASKS: TasksChoice = { mode: 'off', site: '', cloudId: '', email: '', token: undefined }

export interface ProjectDraft {
  name: string
  folder: string
  tasks: TasksChoice
}

/** What the user chooses in the setup. */
export interface Draft {
  /** The words of the command. */
  shell: string[]
  /** One more agent, run by a wrapper. As the default it takes the place of defaultAgent, under
   *  whatever name it gets. */
  wrapper: { name: string; harness: Harness; command: string[] | string; isDefault: boolean } | null
  defaultAgent: string
  permissions: string
  browser: boolean
  phone: boolean
  /** Whether a pop-up of web push says only that a session needs you, has finished or has stopped. */
  hideDetails: boolean
  updateCheck: boolean
  palette: string
  projects: ProjectDraft[]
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
  projects: settings.projects.map(({ name, folder, tasks }) => ({ name, folder, tasks: choiceOf(tasks) })),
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

export const choiceOf = (tasks: ProjectTasks | undefined): TasksChoice =>
  tasks ? { mode: tasks.mode, site: tasks.site, cloudId: tasks.cloud_id, email: tasks.email, token: placeOf(tasks.token) } : NO_TASKS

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
const FLAGS = { jira: 'jira', github: 'github', builtin: 'tasks' } as const
/** The shape of a Jira project's key. */
const PROJECT = /^[A-Z][A-Z0-9_]{1,99}$/

/** Writes where the tickets of one project come from. Nothing that the user leaves is deleted, so that going back is easy. */
function applyTasks(text: string, { name, tasks }: ProjectDraft, before: ProjectTasks | undefined): { text: string; changes: Change[] } {
  let next = text
  const changes: Change[] = []
  const old = choiceOf(before)
  const put = (key: string, what: string, value: Value | undefined, is: string) => {
    next = setValue(next, ['projects', name, 'tasks', key], value)
    changes.push({ what, is })
  }
  const isNew = tasks.mode !== old.mode
  if (isNew) put('mode', `Tickets of ${name} come from`, tasks.mode, tasks.mode === 'off' ? 'nowhere' : wordOf(tasks.mode))
  if (tasks.mode !== 'jira') return { text: next, changes }
  if (tasks.site !== old.site) put('site', `The Jira site of ${name}`, tasks.site, tasks.site)
  if (tasks.email !== old.email) put('email', `The Jira email of ${name}`, tasks.email, tasks.email)
  if (!same(tasks.token, old.token)) put('token', `The Jira token of ${name} is`, tasks.token, inWords(tasks.token))
  if (tasks.cloudId !== old.cloudId) put('cloud_id', `The Jira cloud ID of ${name}`, tasks.cloudId || undefined, tasks.cloudId || 'none')
  if (isNew && before) {
    // Repositories of GitHub would make the file invalid.
    const boards = before.boards.filter((board) => PROJECT.test(board))
    if (boards.length < before.boards.length) put('boards', `The boards of ${name}`, boards.length > 0 ? boards : undefined, boards.join(', ') || 'none')
    if (before.write) changes.push({ what: `Tickets of ${name} can be changed in`, is: wordOf('jira') })
  }
  return { text: next, changes }
}

/** A flag that goes on would wake up projects whose mode it held back. They showed no tickets, so they get none. */
function keepOff(text: string, before: string, settings: SetupSettings, projects: ProjectDraft[]): { text: string; changes: Change[] } {
  let next = text
  const changes: Change[] = []
  const isOn = (of: string, mode: keyof typeof FLAGS) => valueAt(readConfig(of), ['experimental', FLAGS[mode]]) === true
  for (const { name, tasks } of settings.projects) {
    const path = ['projects', name, 'tasks', 'mode']
    const held = (Object.keys(FLAGS) as (keyof typeof FLAGS)[]).find((mode) => mode === valueAt(readConfig(before), path))
    const now = projects.find((one) => one.name === name)?.tasks.mode ?? tasks.mode
    if (!held || now !== 'off' || tasks.mode !== 'off' || isOn(before, held) || !isOn(text, held)) continue
    next = setValue(next, path, 'off')
    changes.push({ what: `Tickets of ${name} come from`, is: 'nowhere' })
  }
  return { text: next, changes }
}

/** The flags are for the whole app: on for what a project uses, and off for what the last one left. */
function applyFlags(text: string, settings: SetupSettings, projects: ProjectDraft[]): string {
  let next = text
  const old = (name: string): TasksMode => settings.projects.find((one) => one.name === name)?.tasks?.mode ?? 'off'
  const moved = projects.filter(({ name, tasks }) => name !== '' && tasks.mode !== old(name))
  if (moved.length === 0) return text
  const kept = settings.projects.filter(({ name }) => !projects.some((one) => one.name === name)).map(({ name }) => old(name))
  const used = new Set<TasksMode>([...kept, ...projects.filter(({ name }) => name !== '').map(({ tasks }) => tasks.mode)])
  used.delete('off')
  const left = new Set(moved.map(({ name }) => old(name)))
  // The flag of SessionBay Tasks alone keeps its boards published, so it goes too when the last source does.
  if (used.size === 0) left.add('builtin')
  for (const mode of Object.keys(FLAGS) as (keyof typeof FLAGS)[]) {
    const path = ['experimental', FLAGS[mode]]
    if (moved.some(({ tasks }) => tasks.mode === mode)) next = setValue(next, path, true)
    else if (left.has(mode) && !used.has(mode) && valueAt(readConfig(text), path) === true) next = setValue(next, path, false)
  }
  return next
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
    changes.push({ what: `The agent ${wrapper.name} runs`, is: joinCommand(wrapper.command as string[]) })
  }
  const flagged = keepOff(applyFlags(next, settings, draft.projects), text, settings, draft.projects)
  next = flagged.text
  changes.push(...flagged.changes)
  for (const project of draft.projects) {
    const { name, folder } = project
    if (name === '' || folder === '') continue
    const old = settings.projects.find((one) => one.name === name)
    if (old?.folder !== folder) {
      next = setValue(next, ['projects', name, 'folder'], folder)
      changes.push({ what: `Tickets of ${name} open in`, is: folder })
    }
    const tickets = applyTasks(next, project, old?.tasks)
    next = tickets.text
    changes.push(...tickets.changes)
  }
  const listen = writeListen(draft.listen)
  if (info.listen.by === '' && listen !== settings.listen) {
    next = setValue(next, ['listen'], listen)
    changes.push({ what: 'SessionBay is served at', is: listen })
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
    put(['updates', 'codex'], 'The update check of Codex in sessions SessionBay starts', codex, codex ? 'kept' : 'skipped')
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

const lacks = ({ mode, site, email, token }: TasksChoice) => mode === 'jira' && !(site && email && token)

/** Jira was chosen and nothing of it is filled in yet, which is no mistake either. */
export const isJiraEmpty = ({ mode, site, email, token }: TasksChoice) => mode === 'jira' && !site && !email && !token

/** Whether nothing but such a choice stands in the way. */
export const isJiraUntouched = ({ projects }: Draft) => projects.filter(({ tasks }) => lacks(tasks)).every(({ tasks }) => isJiraEmpty(tasks)) && projects.some(({ tasks }) => lacks(tasks))

/** The draft with the tickets as they are in force, for a look at an earlier step. */
export const withoutTickets = (draft: Draft, settings: SetupSettings): Draft => ({
  ...draft, projects: draft.projects.map((one) => ({ ...one, tasks: choiceOf(settings.projects.find(({ name }) => name === one.name)?.tasks) })),
})

const bare = (site: string) => site.replace(/\/+$/, '')

/** The choice with another site. A token and a cloud ID that are known for some site never go to another one by
 *  themselves, and come back with theirs. */
export function withSite(tasks: TasksChoice, site: string, others: TasksChoice[]): TasksChoice {
  type Login = NonNullable<TasksChoice['login']>
  const known: Login[] = [...(tasks.login ? [tasks.login] : []), ...others].filter((one) => one.site !== '')
  const isHere = (one: Login) => bare(one.site) === bare(site)
  const isOfOther = (has: (one: Login) => boolean) => known.some((one) => !isHere(one) && has(one)) && !known.some((one) => isHere(one) && has(one))
  const token = tasks.token && isOfOther((one) => same(one.token, tasks.token)) ? undefined : tasks.token
  const cloudId = tasks.cloudId && isOfOther((one) => one.cloudId === tasks.cloudId) ? '' : tasks.cloudId
  const isCleared = token !== tasks.token || cloudId !== tasks.cloudId
  const home = known.find(isHere)
  const { login = isCleared && tasks.site ? { site: tasks.site, token: tasks.token, cloudId: tasks.cloudId } : undefined } = tasks
  return { ...tasks, login, site, token: token ?? home?.token, cloudId: cloudId || (home?.cloudId ?? '') }
}

/** The choice once its site is typed to the end: what it has of a login is for that site from then on. */
export const boundToSite = (tasks: TasksChoice): TasksChoice =>
  /^https:\/\/[^/\s]+$/.test(bare(tasks.site)) && (tasks.token || tasks.cloudId) ? { ...tasks, login: { site: tasks.site, token: tasks.token, cloudId: tasks.cloudId } } : tasks

/** Says that a login was left behind with its site, "" when none was. */
export const leftLogin = ({ site, token, login }: TasksChoice): string =>
  login && site !== '' && !token && bare(login.site) !== bare(site) ? `The token and the cloud ID were for ${login.site}, and are not used for another site. Enter those of this one.` : ''

/** What is still missing for the tickets, "" when nothing is. */
export function wrongTasks({ projects }: Draft): string {
  const without = projects.find(({ tasks }) => lacks(tasks))
  return without ? `Jira for ${without.name} needs its site, your email and where the token is.` : ''
}

/** Why the draft cannot be used, "" when it can. The daemon checks the rest. */
export function wrongDraft({ projects, listen, ntfy, wrapper }: Draft, agents: string[]): string {
  if (wrapper) {
    const wrong = wrongName('agents', wrapper.name, agents)
    if (wrong) return `The wrapper: ${wrong}`
    if (typeof wrapper.command === 'string') return 'The command of the wrapper has a quote that is not closed.'
    if (!wrapper.command[0]) return 'The wrapper needs its command.'
  }
  if (ntfy.enabled && ntfy.topic === '') return 'ntfy needs a topic.'
  if (!isPort(listen.port)) return 'The port is a number from 1 to 65535.'
  if (listen.host === '') return 'Enter the address to listen at.'
  if (projects.some(({ name, folder }) => (name === '') !== (folder === ''))) return 'Each project needs its key and its folder.'
  const names = projects.map(({ name }) => name).filter(Boolean)
  return new Set(names).size < names.length ? 'Two projects have the same key.' : ''
}
