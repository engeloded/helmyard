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
  github: 'GitHub Issues',
  builtin: 'SessionBay Tasks',
  parent_session: 'Session that started it',
}

/** Each palette with its season, or as one with no scene. The file keeps the name alone. */
const PALETTE_WORDS: Record<string, string> = {
  bay: 'Bay, dusk',
  seasons: 'Follow the seasons',
  fern: 'Fern, spring',
  lagoon: 'Lagoon, summer',
  lichen: 'Lichen, autumn',
  iris: 'Iris, winter',
  paper: 'Paper, plain',
  graphite: 'Graphite, plain',
}

/** `path` is the setting: what it means decides about some words. */
export function wordOf(choice: string, path?: string): string {
  if (path === 'theme.palette' && PALETTE_WORDS[choice]) return PALETTE_WORDS[choice]
  if (path === 'permissions') return modeName(undefined, choice as PermissionMode)
  if (path === 'terminal.view') return choice === 'own' ? 'SessionBay’s own' : choice
  if (path === 'terminal.agent_screen') return choice === 'agent' ? 'Agent’s choice' : 'Normal'
  if (WORDS[choice]) return WORDS[choice]
  const words = choice.replaceAll('_', ' ')
  return words && words[0].toUpperCase() + words.slice(1)
}
