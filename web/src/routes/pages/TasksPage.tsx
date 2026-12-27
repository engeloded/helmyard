import { useState } from 'react'
import { Search } from 'lucide-react'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { waitingIn } from '@/components/GroupList'
import { LaunchDialog } from '@/components/LaunchDialog'
import { TicketSections } from '@/components/tasks/TicketSections'
import { TicketsStatus } from '@/components/tasks/TicketsStatus'
import type { TicketStart } from '@/hooks/useActionPrompt'
import { usePageTitle } from '@/hooks/usePageTitle'
import { useTickets } from '@/hooks/useTickets'
import { firstLoad, ticketSections } from '@/lib/tickets'
import { useShell } from '../shellContext'

const note = 'py-10 text-center text-sm text-muted-foreground'

/** The user's tickets by epic, each with what can be started for it. */
export function TasksPage() {
  const { snapshot } = useShell()
  // The daemon announces new tickets; the sessions of a ticket change with the live ones.
  const { list, error, tryAgain, asking } = useTickets(`${snapshot?.tickets_updated_at} ${snapshot?.sessions.map((s) => s.id).join()}`)
  const [text, setText] = useState('')
  const [mine, setMine] = useState(false)
  const [start, setStart] = useState<TicketStart | null>(null)
  usePageTitle('Tasks')

  const sections = list ? ticketSections(list.items, { text, mine }) : []
  return (
    <div className="space-y-5">
      <h1 className="text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">Tasks</h1>
      <div className="flex flex-wrap items-center gap-3">
        <div className="relative min-w-0 flex-1 md:max-w-sm">
          <Search aria-hidden="true" className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
          <Input
            type="search"
            value={text}
            onChange={(e) => setText(e.target.value)}
            placeholder="Filter tickets"
            aria-label="Filter tickets"
            className="min-tap-44 rounded-full pl-9"
          />
        </div>
        <label className="inline-flex min-tap-44 items-center gap-2 text-sm">
          <Checkbox checked={mine} onCheckedChange={(on) => setMine(on === true)} />
          Mine
        </label>
      </div>

      {error && (
        <p role="alert" className="text-sm text-destructive-text">
          The tickets could not be read: {error}
        </p>
      )}
      {(list ? firstLoad(list) : !error) && <p className={`animate-pulse ${note}`}>Loading tickets…</p>}
      {list && (
        <>
          <TicketsStatus list={list} asking={asking} onTryAgain={() => void tryAgain()} />
          {!firstLoad(list) && !list.error && list.items.length === 0 && (
            <p className={note}>No open tickets. The search for yours is tasks.my_tickets in the configuration.</p>
          )}
          {list.items.length > 0 && sections.length === 0 && <p className={note}>No ticket matches the filter.</p>}
          <TicketSections
            sections={sections}
            sessions={new Map(snapshot?.sessions.map((s) => [s.id, s]))}
            waiting={waitingIn(snapshot)}
            onStart={(ticket, action) => setStart({ ticket, action })}
          />
        </>
      )}

      {start && <LaunchDialog start={start} onClose={() => setStart(null)} />}
    </div>
  )
}
