import type { Harness } from '@/api/types'

const NAMES: Record<string, string> = { claude: 'Claude Code', codex: 'Codex' }
export const agentName = (harness: Harness | string) => NAMES[harness] ?? harness
