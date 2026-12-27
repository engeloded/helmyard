import type { Session } from '@/api/types'

/** What the user calls a session: its label, else the daemon's name for it. */
export function sessionLabel(s: Partial<Pick<Session, 'label' | 'name' | 'id'>>): string {
  return s.label || s.name || s.id || ''
}
