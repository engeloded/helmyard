import type { Ticket, TicketList } from '@/api/types'

/** The tickets of one epic, or those without one. */
export interface TicketSection {
  /** The epic's key, "" for the tickets without one. */
  key: string
  /** The epic itself, when the list holds it. */
  epic?: Ticket
  tickets: Ticket[]
}

export interface TicketFilter {
  text: string
  mine: boolean
}

function matches(ticket: Ticket, { text, mine }: TicketFilter): boolean {
  if (mine && !ticket.mine) return false
  const wanted = text.trim().toLowerCase()
  const said = [ticket.key, ticket.title, ticket.type, ticket.status, ...ticket.labels]
  return !wanted || said.some((part) => part?.toLowerCase().includes(wanted))
}

/** The epics with their tickets in the server's order, then the tickets without an epic. An
 *  epic stays above the tickets that the filter leaves of it. */
export function ticketSections(items: Ticket[], filter: TicketFilter): TicketSection[] {
  const sections = new Map<string, TicketSection>()
  const none: TicketSection = { key: '', tickets: [] }
  const section = (key: string) => {
    const found = sections.get(key) ?? { key, tickets: [] }
    sections.set(key, found)
    return found
  }
  for (const ticket of items) {
    if (ticket.is_epic) section(ticket.key).epic = ticket
    else (ticket.epic_key ? section(ticket.epic_key) : none).tickets.push(ticket)
  }
  return [...sections.values(), none]
    .map((s) => ({ ...s, tickets: s.tickets.filter((t) => matches(t, filter)) }))
    .filter((s) => s.tickets.length > 0 || (s.epic !== undefined && matches(s.epic, filter)))
}

/** Nothing has been read yet, and it is being read now. */
export const firstLoad = (list: TicketList) => !list.fetched_at && !list.error && list.refreshing
