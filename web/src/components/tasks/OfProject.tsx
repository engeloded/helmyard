import type { ReactNode } from 'react'
import { ProjectOpen, useEnds } from '@/lib/tasks/origins'

/** Whatever is open for a project is in here: panels, questions, dialogs, selections. All of it ends together when the
 *  tickets of the project come from somewhere else. */
export function OfProject({ name, children }: { name: string | undefined; children: ReactNode }) {
  return (
    <ProjectOpen.Provider key={useEnds(name)} value={name}>
      {children}
    </ProjectOpen.Provider>
  )
}
