import { useMemo } from 'react'
import type { Snapshot } from '@/api/types'
import { serverOf } from '@/lib/serverRef'
import { useShell } from '@/routes/shellContext'

/** useAway tells whether a session, group or wait is on a server that is not connected. How it stands
 *  is not known then: what the page still has of it is from before. */
export function useAway(): (ref: string) => boolean {
  const { servers = [] } = useShell()
  const away = servers.filter(({ state }) => state !== 'online').map(({ key }) => key).join(' ')
  return useMemo(() => {
    const keys = new Set(away.split(' ').filter(Boolean))
    return (ref: string) => keys.has(serverOf(ref))
  }, [away])
}

/** What a snapshot says for certain to wait. */
export const knownWaits = (snapshot: Snapshot, isAway: (ref: string) => boolean): Snapshot => ({
  ...snapshot,
  needs_you: snapshot.needs_you.filter((wait) => !isAway(wait.key)),
  groups: snapshot.groups.map((group) => (isAway(group.key) ? { ...group, needs_you: 0 } : group)),
})
