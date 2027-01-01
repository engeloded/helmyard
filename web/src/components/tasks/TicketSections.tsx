import { TicketActions, TicketFacts, TicketKey, TicketRow, TicketSessions, type TicketContext } from '@/components/tasks/TicketRow'
import type { TicketSection } from '@/lib/tickets'

/** One section per epic, with its own buttons and sessions, then the tickets without one. */
export function TicketSections({ sections, ...context }: { sections: TicketSection[] } & TicketContext) {
  return (
    <div className="grid items-start gap-x-5 gap-y-7 md:grid-cols-2 xl:grid-cols-3">
      {sections.map(({ key, epic, tickets }) => (
        <section
          key={key}
          aria-label={key ? (epic?.title ?? key) : 'No epic'}
          className="min-w-0"
        >
          <div className="mb-2 flex min-h-9 flex-wrap items-center gap-x-3 gap-y-1 px-1.5">
            {epic ? <TicketKey ticket={epic} /> : key && <span className="font-mono text-xs text-muted-foreground">{key}</span>}
            <h2 className="order-first min-w-0 basis-full break-words text-sm font-medium text-muted-foreground">{key ? (epic?.title ?? key) : 'No epic'}</h2>
            {epic && (
              <>
                <TicketFacts ticket={epic} />
                <TicketSessions ticket={epic} sessions={context.sessions} snapshot={context.snapshot} />
                <span className="ml-auto">
                  <TicketActions ticket={epic} onStart={context.onStart} />
                </span>
              </>
            )}
          </div>
          {tickets.length > 0 && (
            <ul className="space-y-3">
              {tickets.map((ticket) => (
                <TicketRow key={ticket.key} ticket={ticket} {...context} />
              ))}
            </ul>
          )}
        </section>
      ))}
    </div>
  )
}
