import { useMemo, type ReactNode } from 'react'
import { ProjectOpen, useEnds } from '@/lib/tasks/origins'

/** Whatever is open for a board of a project is in here: panels, questions, dialogs, selections. All of it ends together
 *  when the tickets of the board come from somewhere else. `board` is left out while nothing is open for one. */
export function OfProject({ name, board, children }: { name: string | undefined; board?: string; children: ReactNode }) {
  const at = useMemo(() => ({ project: name, board }), [name, board])
  return (
    <ProjectOpen.Provider key={useEnds(name, board)} value={at}>
      {children}
    </ProjectOpen.Provider>
  )
}
