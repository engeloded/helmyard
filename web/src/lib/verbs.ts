import type { ChatVerb } from '@/api/types'

/** What an agent does with a tool, in a word. */
export const VERBS: Record<ChatVerb, string> = {
  read: 'Read',
  edit: 'Edit',
  run: 'Run',
  search: 'Search',
  fetch: 'Open',
  agent: 'Agent',
  ask: 'Ask',
  other: 'Tool',
}
