import { type RefObject } from 'react'
import { Columns3, HelpCircle, List, Plus, RefreshCw, Search, X } from 'lucide-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import type { TaskBoard } from '@/api/tasks'
import { cn } from '@/lib/utils'
import { GROUPINGS, type Grouping, type TasksSearch } from '@/lib/tasks/search'
import { fieldLook } from '@/lib/tasks/look'

interface Props {
  boards: TaskBoard[]
  board?: TaskBoard
  search: TasksSearch
  onSearch: (next: TasksSearch) => void
  words: string
  onWords: (words: string) => void
  filter: RefObject<HTMLInputElement | null>
  /** When the tickets were read, in words. */
  read?: string
  busy: boolean
  onRefresh: () => void
  onNew: () => void
  onKeys: () => void
}

const icon = 'min-tap-44 h-9 w-9 shrink-0 p-0'
const chooser = cn(fieldLook, 'w-auto max-w-[14rem] py-1.5')
const GROUP_WORDS: Record<Grouping, string> = { state: 'By state', epic: 'By epic', priority: 'By priority' }

/** The name of the page, its board, and how the tickets are shown. */
export function TaskHead({ boards, board, search, onSearch, words, onWords, filter, read, busy, onRefresh, onNew, onKeys }: Props) {
  const columns = search.view === 'columns'
  const { q: _, ...withoutQ } = search
  // The words go to the source: as a filter they would hide what it finds in the texts.
  const everywhere = () => {
    if (!board?.can.search || !words.trim()) return
    onSearch({ ...search, q: words.trim(), filter: undefined })
    onWords('')
  }
  return (
    <header className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-[1.75rem] font-semibold leading-[1.08] tracking-[-0.035em] md:pt-2 md:text-[2.625rem]">Tasks</h1>
        {boards.length > 1 && (
          <select aria-label="Board" className={chooser} value={board?.id ?? ''} onChange={(event) => onSearch({ ...withoutQ, ticket: undefined, board: event.target.value, closed: boards.find((one) => one.id === event.target.value)?.can.closed ? search.closed : undefined })}>
            {boards.map((one) => (
              <option key={one.id} value={one.id}>
                {one.name}
              </option>
            ))}
          </select>
        )}
        <span className="ml-auto flex items-center gap-1">
          {read && <span className="hidden text-xs text-muted-foreground sm:inline">{read}</span>}
          {board && (
            <Tip label="Read again">
              <Button variant="ghost" size="sm" className={icon} aria-label="Read again" disabled={busy} onClick={onRefresh}>
                <RefreshCw aria-hidden="true" className={cn('h-4 w-4', busy && 'animate-spin')} />
              </Button>
            </Tip>
          )}
          <Tip label="Keys">
            <Button variant="ghost" size="sm" className={cn(icon, 'hidden md:inline-flex')} aria-label="Keys" onClick={onKeys}>
              <HelpCircle aria-hidden="true" className="h-4 w-4" />
            </Button>
          </Tip>
          {board?.can.create && (
            <Button size="sm" className="min-tap-44" onClick={onNew}>
              <Plus aria-hidden="true" className="mr-1 h-4 w-4" />
              New ticket
            </Button>
          )}
        </span>
      </div>
      {board && (
        <div className="flex flex-wrap items-center gap-2.5">
          <div className="relative min-w-52 flex-1 md:max-w-sm">
            <Search aria-hidden="true" className="pointer-events-none absolute left-3 top-1/2 h-4 w-4 -translate-y-1/2 text-muted-foreground" />
            <Input
              ref={filter}
              type="search"
              value={words}
              placeholder="Filter tickets"
              aria-label="Filter tickets"
              className="min-h-11 rounded-full pl-9 text-base md:min-h-0 md:text-sm"
              onChange={(event) => onWords(event.target.value)}
              onKeyDown={(event) => {
                if (event.key === 'Enter') everywhere()
                if (event.key === 'Escape') {
                  event.preventDefault()
                  if (words) onWords('')
                  else event.currentTarget.blur()
                }
              }}
            />
          </div>
          {board.can.search && words.trim() !== '' && words.trim() !== search.q && (
            <Button size="sm" variant="outline" className="min-tap-44" onClick={everywhere}>
              Search all texts
            </Button>
          )}
          <select
            aria-label="Group"
            className={chooser}
            value={search.group ?? 'state'}
            onChange={(event) => onSearch({ ...search, group: event.target.value === 'state' ? undefined : (event.target.value as TasksSearch['group']) })}
          >
            {GROUPINGS.map((one) => (
              <option key={one} value={one}>
                {GROUP_WORDS[one]}
              </option>
            ))}
          </select>
          <Tip label={columns ? 'Show as a list' : 'Show in columns'}>
            <Button variant="outline" size="sm" className={icon} aria-label="Columns" aria-pressed={columns} onClick={() => onSearch({ ...search, view: columns ? undefined : 'columns' })}>
              {columns ? <List aria-hidden="true" className="h-4 w-4" /> : <Columns3 aria-hidden="true" className="h-4 w-4" />}
            </Button>
          </Tip>
          {board.can.closed && (
            <label className="min-tap-44 inline-flex cursor-pointer items-center gap-2 px-1 text-sm">
              <Checkbox checked={Boolean(search.closed)} onCheckedChange={(checked) => onSearch({ ...search, closed: checked === true || undefined })} />
              Closed too
            </label>
          )}
        </div>
      )}
      {search.q && board?.can.search && (
        <p className="flex flex-wrap items-center gap-2 text-sm">
          <span className="min-w-0 break-words">Tickets with “{search.q}” anywhere in them</span>
          <Button size="sm" variant="ghost" className="min-tap-44 h-8" onClick={() => onSearch(withoutQ)}>
            <X aria-hidden="true" className="mr-1 h-3.5 w-3.5" />
            All tickets
          </Button>
        </p>
      )}
    </header>
  )
}
