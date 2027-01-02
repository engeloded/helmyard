import type { useTasksSetup } from '@/hooks/useTasksSetup'
import { ENGINE_CARD, EngineSetup } from './EngineSetup'

/** On the Settings page: the install of SessionBay Tasks. Nothing where it cannot be installed. */
export function TasksPanel({ engine }: { engine: ReturnType<typeof useTasksSetup> }) {
  const { setup, failure } = engine
  if (!setup?.supported && !failure) return null
  const isUnused = setup?.supported === true && setup.usable && setup.used_by.length === 0
  return (
    <section id={ENGINE_CARD} aria-label="SessionBay Tasks" className="scroll-mt-32 md:scroll-mt-20">
      <h3 className="mb-1.5 px-1.5 text-sm font-medium text-muted-foreground">SessionBay Tasks</h3>
      <div className="glass space-y-3 rounded-[1.375rem] p-4 text-sm">
        <p className="text-muted-foreground">Ticket boards on this machine, for you and your agents. They are optional, and nothing is installed before you ask for it.</p>
        <EngineSetup engine={engine} canRemove />
        {isUnused && <p className="text-muted-foreground">To use it, open a project above and choose it under “Tickets from”.</p>}
      </div>
    </section>
  )
}
