// The choices of the config file in words.

import type { PermissionMode } from '@/api/types'
import { modeName } from '@/lib/permissionModes'

const WORDS: Record<string, string> = {
  claude: 'Claude Code',
  with_parent: 'With their session',
  resume: 'Resume',
  continue: 'Resume and go on',
  ask: 'Ask',
  default: 'Normal',
  off: 'Off',
  parent_session: 'Session that started it',
}

/** `path` is the setting: what it means decides about some words. */
export function wordOf(choice: string, path?: string): string {
  if (path === 'permissions') return modeName(undefined, choice as PermissionMode)
  if (path === 'terminal.view') return choice === 'own' ? 'SessionBay’s own' : choice
  if (path === 'terminal.agent_screen') return choice === 'agent' ? 'Agent’s choice' : 'Normal'
  if (WORDS[choice]) return WORDS[choice]
  const words = choice.replaceAll('_', ' ')
  return words && words[0].toUpperCase() + words.slice(1)
}
