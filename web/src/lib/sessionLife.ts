import type { Session } from '@/api/types'

/** What of a session makes its page read the row again when it changes. */
export const lifeOf = (row: Pick<Session, 'state' | 'agent_exited' | 'exit_code' | 'label' | 'restart_run_id' | 'temporary'>) =>
  `${row.state} ${row.agent_exited} ${row.exit_code} ${row.label ?? ''} ${row.restart_run_id ?? ''} ${row.temporary ?? false}`
