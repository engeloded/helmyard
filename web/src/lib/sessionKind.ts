import type { Session } from '@/api/types'

/** Whether a session is only a shell, without an agent. Its agent's name does not tell. */
export const isShell = (session: Pick<Session, 'harness'>) => session.harness === 'shell'

/** What a session runs, in a few words. */
export const kindOf = (session: Pick<Session, 'harness' | 'agent' | 'permission_mode'>) =>
  isShell(session) ? 'shell' : `${session.agent}, ${session.permission_mode}`
