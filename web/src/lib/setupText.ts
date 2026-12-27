import type { SetupInfo, SetupSettings } from '@/api/setup'
import { setValue } from './config/configText'
import { isPort, readListen, writeListen, type Listen } from './listen'

/** What the user chooses in the setup. */
export interface Draft {
  /** One word of the command on each line. */
  shell: string
  projects: { name: string; folder: string }[]
  listen: Listen
  ntfy: { enabled: boolean; server: string; topic: string; tokenEnv: string; includeText: boolean }
  publicUrl: string
  /** Whether sessions of Codex skip its update check, as they do by default. */
  codexSkipsUpdates: boolean
}

export const draftOf = (settings: SetupSettings): Draft => ({
  shell: settings.shell.join('\n'),
  projects: settings.projects,
  listen: readListen(settings.listen),
  ntfy: ntfyOf(settings),
  publicUrl: settings.public_url,
  codexSkipsUpdates: !settings.updates.codex,
})

const ntfyOf = ({ alerts: { ntfy } }: SetupSettings): Draft['ntfy'] => ({
  enabled: ntfy.enabled,
  server: ntfy.server,
  topic: ntfy.topic,
  tokenEnv: ntfy.token_env,
  includeText: ntfy.include_text,
})

const wordsOf = (shell: string) => shell.split('\n').map((line) => line.trim()).filter(Boolean)

export interface Change {
  what: string
  is: string
}

/** The text with what the user chose, and each change in words. What stays as it was is not
 *  written, so that a default remains one. */
export function applyDraft(text: string, settings: SetupSettings, draft: Draft, info: SetupInfo): { text: string; changes: Change[] } {
  let next = text
  const changes: Change[] = []
  const shell = wordsOf(draft.shell)
  if (shell.length > 0 && shell.join('\n') !== settings.shell.join('\n')) {
    next = setValue(next, ['shell'], shell)
    changes.push({ what: 'A shell session runs', is: shell.join(' ') })
  }
  for (const { name, folder } of draft.projects) {
    if (name === '' || folder === '' || settings.projects.some((old) => old.name === name && old.folder === folder)) continue
    next = setValue(next, ['projects', name, 'folder'], folder)
    changes.push({ what: `Tickets of ${name} open in`, is: folder })
  }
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
  const codex = !draft.codexSkipsUpdates
  if (codex !== settings.updates.codex) {
    put(['updates', 'codex'], 'The update check of Codex in sessions Helmyard starts', codex, codex ? 'kept' : 'skipped')
  }
  return { text: next, changes }
}

/** Why the draft cannot be used, "" when it can. The daemon checks the rest. */
export function wrongDraft({ projects, listen, ntfy }: Draft): string {
  if (ntfy.enabled && ntfy.topic === '') return 'ntfy needs a topic.'
  if (!isPort(listen.port)) return 'The port is a number from 1 to 65535.'
  if (listen.host === '') return 'Enter the address to listen at.'
  if (projects.some(({ name, folder }) => (name === '') !== (folder === ''))) return 'Each project needs its key and its folder.'
  const names = projects.map(({ name }) => name).filter(Boolean)
  return new Set(names).size < names.length ? 'Two projects have the same key.' : ''
}
