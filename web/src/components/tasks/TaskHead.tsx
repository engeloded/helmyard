import { useId, type RefObject } from 'react'
import { Link } from '@tanstack/react-router'
import { HelpCircle, Plus, RefreshCw, Search, Settings2, X } from 'lucide-react'
import { Button, buttonVariants } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { Tip } from '@/components/ui/tip'
import type { TaskBoard, TaskProject } from '@/api/tasks'
import { cn } from '@/lib/utils'
import { Segmented } from '@/components/ui/segmented'
import { sortsOf } from '@/lib/tasks/arrange'
import { groupings, type Facet } from '@/lib/tasks/facets'
import type { TasksSearch, View } from '@/lib/tasks/search'
import { fieldLook, labelLook } from '@/lib/tasks/look'
import { ChosenFilters, TaskFilter } from './TaskFilter'

interface Props {
  projects: TaskProject[]
  project?: TaskProject
  boards: TaskBoard[]
  board?: TaskBoard
  search: TasksSearch
  onSearch: (next: TasksSearch) => void
  words: string
  onWords: (words: string) => void
  filter: RefObject<HTMLInputElement | null>
  facets: Facet[]
  /** Whether the choice of filters is open. */
  choosing: boolean
  onChoosing: (open: boolean) => void
  /** When the tickets were read, in words. */
  read?: string
  busy: boolean
  onRefresh: () => void
  onNew: () => void
  onKeys: () => void
}

const icon = 'min-tap-44 h-9 w-9 shrink-0 p-0'
const chooser = cn(fieldLook, 'w-auto max-w-[14rem] py-1.5')
const VIEW_WORDS: { value: View; label: string }[] = [
  { value: 'list', label: 'List' },
  { value: 'tree', label: 'Tree' },
  { value: 'order', label: 'Order' },
  { value: 'columns', label: 'Columns' },
]

/** How the rows are grouped and sorted. On a phone it stands among the filters, with its names. */
function Arrangement({ board, facets, search, onSearch, named }: { board: TaskBoard; named?: boolean } & Pick<Props, 'facets' | 'search' | 'onSearch'>) {
  const id = useId()
  const hasGroups = search.view === undefined || search.view === 'columns'
  const groups = [{ value: 'state', label: 'State' }, ...groupings(facets).map((facet) => ({ value: facet.id, label: facet.name })), { value: 'none', label: 'No groups' }]
  const group = groups.some(({ value }) => value === search.group) ? search.group : 'state'
  const choosers = [
    ...(hasGroups ? [{ name: 'Group', value: group, options: groups.map((one) => (named || one.value === 'none' ? one : { ...one, label: `Group: ${one.label.toLowerCase()}` })), set: (value: string) => ({ group: value }) }] : []),
    { name: 'Sort', value: search.sort ?? 'urgent', options: sortsOf(board), set: (value: string) => ({ sort: value as TasksSearch['sort'] }) },
  ]
  return choosers.map(({ name, value, options, set }) => (
    <div key={name} className={cn(named && 'space-y-1')}>
      <label htmlFor={`${id} ${name}`} className={named ? labelLook : 'sr-only'}>
        {name}
      </label>
      <select id={`${id} ${name}`} className={named ? fieldLook : chooser} value={value} onChange={(event) => onSearch({ ...search, ...set(event.target.value) })}>
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
    </div>
  ))
}

/** The name of the page, its board, and how the tickets are shown. */
export function TaskHead({ projects, project, boards, board, search, onSearch, words, onWords, filter, facets, choosing, onChoosing, read, busy, onRefresh, onNew, onKeys }: Props) {
  const { q: _, ...withoutQ } = search
  // The words go to the source: as a filter they would hide what it finds in the texts.
  const everywhere = () => {
    if (!board?.can.search || !words.trim()) return
    onSearch({ ...search, q: words.trim(), filter: undefined })
    onWords('')
  }
  /** Another board has other tickets and other values. */
  const elsewhere = { ...withoutQ, ticket: undefined, where: undefined, every: undefined, group: undefined }
  return (
    <header className="space-y-3">
      <div className="flex flex-wrap items-center gap-3">
        <h1 className="text-[1.75rem] font-display font-normal leading-[1.08] tracking-[-0.02em] md:pt-2 md:text-[2.625rem]">Tasks</h1>
        {projects.length > 1 && (
          <select aria-label="Project" className={chooser} value={project?.name ?? ''} onChange={(event) => onSearch(project || search.project ? { ...elsewhere, project: event.target.value, board: undefined, closed: undefined } : { ...search, project: event.target.value })}>
            {!project && <option value="">Choose a project</option>}
            {projects.map(({ name }) => (
              <option key={name} value={name}>
                {name}
              </option>
            ))}
          </select>
        )}
        {boards.length > 1 && (
          <select aria-label="Board" className={chooser} value={board?.id ?? ''} onChange={(event) => onSearch({ ...elsewhere, project: project?.name, board: event.target.value, closed: boards.find((one) => one.id === event.target.value)?.can.closed ? search.closed : undefined })}>
            {boards.map((one) => (
              <option key={one.id} value={one.id}>
                {one.name}
              </option>
            ))}
          </select>
        )}
        <span className="ml-auto flex items-center gap-1">
          {/* On a surface of its own: the scene can stand behind it. */}
          {read && <span className="glass hidden rounded-full px-2.5 py-1 text-xs text-muted-foreground sm:inline">{read}</span>}
          {board && (
            <Tip label="Read again">
              <Button variant="ghost" size="sm" className={icon} aria-label="Read again" disabled={busy} onClick={onRefresh}>
                <RefreshCw aria-hidden="true" className={cn('h-4 w-4', busy && 'animate-spin')} />
              </Button>
            </Tip>
          )}
          {board?.settings && (
            <Tip label="Board settings">
              <Link to="/tasks/settings" search={{ project: board.project, board: board.id }} aria-label="Board settings" className={cn(buttonVariants({ variant: 'ghost', size: 'sm' }), icon)}>
                <Settings2 aria-hidden="true" className="h-4 w-4" />
              </Link>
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
          <TaskFilter facets={facets} search={search} onSearch={onSearch} open={choosing} onOpen={onChoosing} more={<Arrangement named board={board} facets={facets} search={search} onSearch={onSearch} />} />
          <div className="w-full sm:w-80">
            <Segmented aria-label="View" options={VIEW_WORDS} value={search.view ?? 'list'} onChange={(view) => onSearch({ ...search, view: view as TasksSearch['view'] })} />
          </div>
          <div className="hidden items-center gap-2.5 md:flex">
            <Arrangement board={board} facets={facets} search={search} onSearch={onSearch} />
          </div>
          {board.can.closed && (
            <label className="min-tap-44 inline-flex cursor-pointer items-center gap-2 px-1 text-sm">
              <Checkbox checked={Boolean(search.closed)} onCheckedChange={(checked) => onSearch({ ...search, closed: checked === true || undefined })} />
              Closed too
            </label>
          )}
        </div>
      )}
      {board && <ChosenFilters facets={facets} search={search} onSearch={onSearch} />}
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
