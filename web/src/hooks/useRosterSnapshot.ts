import { useNavigate, useSearch } from '@tanstack/react-router'
import { useMemo } from 'react'
import { onlyServer } from '@/lib/serverRef'
import { ALL_ROSTER_SERVERS } from '@/lib/sessionsSearch'
import { isQuestion, waitFor } from '@/lib/sessionState'
import { useShell } from '@/routes/shellContext'
import { knownWaits, useAway } from './useAway'

/** The snapshot for an overview or a detailed list, scoped to the server named in the address. */
export function useRosterSnapshot(keepAllInAddress = false) {
  const { snapshot: all, servers = [] } = useShell()
  const { server: asked } = useSearch({ strict: false })
  const navigate = useNavigate()
  const isAway = useAway()
  // A removed server hides nothing.
  const only = asked !== undefined && servers.length > 0 && (asked === '' || servers.some(({ key }) => key === asked)) ? asked : null
  const snapshot = useMemo(() => all && knownWaits(only !== null ? onlyServer(all, only) : all, isAway), [all, only, isAway])
  const waits = snapshot?.needs_you.filter((wait) => !wait.ledger_id || waitFor(snapshot, wait.ledger_id) === wait) ?? []
  const onOnly = (server: string | null) => void navigate({
    to: '.',
    search: { server: server ?? (keepAllInAddress ? ALL_ROSTER_SERVERS : undefined) },
    replace: true,
  })
  return { snapshot, only, onOnly, explicit: asked !== undefined, questions: waits.filter(isQuestion), finished: waits.filter((wait) => !isQuestion(wait)) }
}
