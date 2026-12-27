import type { PermissionMode, SessionHarness } from '@/api/types'

interface Words {
  /** As the agent itself calls it. */
  name: string
  about: string
}

const CLAUDE: Record<PermissionMode, Words> = {
  ask: { name: 'Manual', about: 'Asks before it changes a file or runs most commands.' },
  accept_edits: { name: 'Accept edits', about: 'Changes files in its folder without asking. Asks before most commands.' },
  plan: { name: 'Plan', about: 'Reads and makes a plan. Changes nothing until you approve it.' },
  auto: { name: 'Auto', about: 'Changes files and runs commands without asking you. A second model checks what it does.' },
  yolo: { name: 'Bypass permissions', about: 'Changes files and runs commands without asking, and nothing checks them.' },
}

const CODEX: Record<Exclude<PermissionMode, 'plan'>, Words> = {
  ask: { name: 'Read only', about: 'Reads files. Asks before it changes one or uses the internet.' },
  accept_edits: { name: 'Ask for approval', about: 'Changes files and runs commands in its folder. Asks for anything beyond that.' },
  auto: { name: 'Approve for me', about: 'As Ask for approval, but another check decides instead of you, and asks only for what may be unsafe.' },
  yolo: { name: 'Full access', about: 'Changes any file on this computer and uses the internet without asking.' },
}

/** modesOf are the modes that an agent can start in, from the one that asks the most. */
export const modesOf = (harness: SessionHarness | undefined): PermissionMode[] => (harness === 'codex' ? ['ask', 'accept_edits', 'auto', 'yolo'] : ['ask', 'plan', 'accept_edits', 'auto', 'yolo'])

/** modeFor is the mode that the agent has for this one: Codex cannot start planning, and only reads. */
export const modeFor = (harness: SessionHarness | undefined, mode: PermissionMode): PermissionMode => (harness === 'codex' && mode === 'plan' ? 'ask' : mode)

export function modeWords(harness: SessionHarness | undefined, mode: PermissionMode): Words {
  if (harness !== 'codex') return CLAUDE[mode]
  return CODEX[mode === 'plan' ? 'ask' : mode]
}

/** What the mode is called. An unknown one keeps the name it came with. */
export const modeName = (harness: SessionHarness | undefined, mode: PermissionMode): string => modeWords(harness, mode)?.name ?? mode

const FREEDOM: Record<PermissionMode, number> = { ask: 0, plan: 0, accept_edits: 1, auto: 2, yolo: 3 }

/** asksLess says that the agent does more without asking after the change. The daemon has the same
 *  rule, and goes by what the agent really runs with. */
export const asksLess = (from: PermissionMode | undefined, to: PermissionMode) => FREEDOM[to] > (from ? FREEDOM[from] : 0)

/** In the words of the daemon, which are in the line with what a session runs with. */
const CLAUDE_SHOWN: Record<PermissionMode, string> = { ask: 'manual mode', accept_edits: 'accept edits', plan: 'plan mode', auto: 'auto mode', yolo: 'bypass permissions' }
const CODEX_SHOWN: Record<PermissionMode, string> = {
  ask: 'read only, asks first',
  plan: 'plan mode',
  accept_edits: 'workspace access, asks first',
  auto: 'workspace access, approvals reviewed automatically',
  yolo: 'full access, never asks',
}

export const shownAs = (harness: SessionHarness, mode: PermissionMode) => (harness === 'codex' ? CODEX_SHOWN : CLAUDE_SHOWN)[mode]

export const modeShown = (words: string | undefined): PermissionMode | undefined =>
  (Object.keys(CLAUDE_SHOWN) as PermissionMode[]).find((mode) => words === CLAUDE_SHOWN[mode] || words === CODEX_SHOWN[mode])

/** The name of a mode that the daemon gave in its words, or those where no mode has them. */
export function nameShown(words: string): string {
  const mode = modeShown(words)
  return mode ? modeName(words === CLAUDE_SHOWN[mode] ? 'claude' : 'codex', mode) : words
}
