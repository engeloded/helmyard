import type { Task, TaskBoard, TaskRef } from '@/api/tasks'
import { choicesOf } from './fields'
import { chosenBy, groupings, valuesIn, type Facet } from './facets'
import { isClosed, matches, STATES } from './groups'
import { holdersOf, isHolder, partsOf, stepsOf, waitingFor, type Relations } from './relations'
import { SORTS, type Sort, type TasksSearch } from './search'

/** One ticket as a view shows it. */
export interface TaskLine {
  task: Task
  /** In the tree: how deep it stands, and whether others stand below it. */
  depth?: number
  hasParts?: boolean
  /** It is there only for what stands below it. */
  isPassed?: boolean
  /** In the order: what it comes after, and how many wait for it. */
  after?: TaskRef[]
  frees?: number
}

export interface TaskSection {
  id: string
  title: string
  lines: TaskLine[]
}

const SORT_WORDS: Record<Sort, string> = {
  urgent: 'Most urgent first',
  awaited: 'Most waited for first',
  changed: 'Changed last first',
  newest: 'Newest first',
  oldest: 'Oldest first',
  small: 'Smallest first',
  number: 'By number',
}

/** The orders that the board's tickets can be put in. */
export const sortsOf = (board: TaskBoard) =>
  SORTS.filter((sort) => sort !== 'small' || board.fields.some(({ id }) => id === 'effort')).map((value) => ({ value, label: SORT_WORDS[value] }))

const byKey = (a: Task, b: Task) => a.key.localeCompare(b.key, undefined, { numeric: true })
/** A source can give a date alone or with the time. What has none comes last. */
const byDate = (a: string | undefined, b: string | undefined) => (a && b ? a.localeCompare(b) : Number(!a) - Number(!b))

function comparer(sort: Sort, board: TaskBoard, relations: Relations): (a: Task, b: Task) => number {
  const rank = ({ priority }: Task) => priority?.rank ?? Number.MAX_SAFE_INTEGER
  const urgency = (a: Task, b: Task) => rank(a) - rank(b)
  const awaited = (a: Task, b: Task) => waitingFor(relations, b.key).length - waitingFor(relations, a.key).length
  const effort = board.fields.find(({ id }) => id === 'effort')
  const sizes = effort ? choicesOf(effort).map(({ label }) => label) : []
  const size = (task: Task) => {
    const at = sizes.indexOf(valuesIn(task, 'effort')[0])
    return at < 0 ? sizes.length : at
  }
  const orders: Record<Sort, (a: Task, b: Task) => number> = {
    urgent: (a, b) => urgency(a, b) || awaited(a, b) || byDate(a.created, b.created),
    awaited: (a, b) => awaited(a, b) || urgency(a, b),
    changed: (a, b) => (a.updated && b.updated ? byDate(b.updated, a.updated) : byDate(a.updated, b.updated)) || urgency(a, b),
    newest: (a, b) => (a.created && b.created ? byDate(b.created, a.created) : byDate(a.created, b.created)),
    oldest: (a, b) => byDate(a.created, b.created),
    small: (a, b) => size(a) - size(b) || urgency(a, b),
    number: () => 0,
  }
  return (a, b) => orders[sort](a, b) || byKey(a, b)
}

const lines = (tasks: Task[]): TaskLine[] => tasks.map((task) => ({ task }))

function grouped(tasks: Task[], group: string | undefined, facets: Facet[]): TaskSection[] {
  if (group === 'none') return [{ id: 'all', title: 'All tickets', lines: lines(tasks) }]
  const facet = groupings(facets).find(({ id }) => id === group)
  if (!facet) return STATES.map(({ state, name }) => ({ id: state, title: name, lines: lines(tasks.filter((task) => task.state === state)) }))
  // A ticket stands in one group only, so that a key or a change reaches it once.
  // Two values can have the same name, so the values make the group and not their names.
  const order = facet.values.map(({ value }) => value)
  const names = new Map(facet.values.map(({ value, label }) => [value, label]))
  const place = (value: string) => (names.has(value) ? order.indexOf(value) : order.length)
  const groups = new Map<string, { at: number; title: string; tasks: Task[] }>()
  for (const task of tasks) {
    const have = [...valuesIn(task, facet.id)].sort((a, b) => place(a) - place(b))
    const at = have.length === 0 ? Number.MAX_SAFE_INTEGER : have.length > 1 ? order.length : place(have[0])
    const title = have.map((value) => names.get(value) ?? value).join(', ') || `No ${facet.name.toLowerCase()}`
    const id = `${facet.id} ${JSON.stringify(have)}`
    const group = groups.get(id) ?? { at, title, tasks: [] }
    groups.set(id, { ...group, tasks: [...group.tasks, task] })
  }
  return [...groups].sort(([, a], [, b]) => a.at - b.at || a.title.localeCompare(b.title)).map(([id, group]) => ({ id, title: group.title, lines: lines(group.tasks) }))
}

export const foldOf = (key: string) => `tree ${key}`

/** What holds others stands above it, also where the filter leaves only what is below. */
function tree(all: Task[], wanted: Task[], relations: Relations, board: TaskBoard, folded: ReadonlySet<string>): TaskSection[] {
  const isWanted = new Set(wanted.map(({ key }) => key))
  const isShown = new Set([...isWanted, ...wanted.flatMap((task) => holdersOf(relations, task))])
  const place = new Map(all.map(({ key }, at) => [key, at]))
  const inOrder = (tasks: Task[]) => tasks.filter(({ key }) => isShown.has(key)).sort((a, b) => place.get(a.key)! - place.get(b.key)!)
  const seen = new Set<string>()
  const walk = (task: Task, depth: number): TaskLine[] => {
    if (seen.has(task.key)) return []
    seen.add(task.key)
    const below = inOrder(partsOf(relations, task.key))
    const under = below.flatMap((one) => walk(one, depth + 1))
    return [{ task, depth, hasParts: below.length > 0, isPassed: !isWanted.has(task.key) }, ...(folded.has(foldOf(task.key)) ? [] : under)]
  }
  const shown = inOrder(all)
  const tops = shown.filter(({ parent }) => !parent || !relations.known.has(parent))
  const [holders, others] = [tops.filter((task) => isHolder(relations, task)), tops.filter((task) => !isHolder(relations, task))]
  const word = board.parent.toLowerCase()
  const first = holders.flatMap((task) => walk(task, 0))
  const loose = others.filter(({ parent }) => !parent).flatMap((task) => walk(task, 0))
  const away = others.filter(({ parent }) => parent).flatMap((task) => walk(task, 0))
  // Those that hold each other have no top.
  const circles = shown.flatMap((task) => walk(task, 0))
  return [
    { id: 'tree', title: 'Tree', lines: [...first, ...circles] },
    { id: 'away', title: `${board.parent} not listed`, lines: away },
    { id: 'loose', title: `In no ${word}`, lines: loose },
  ]
}

const STEPS = ['Ready to start', 'After those', 'Then', 'Later still']

/** What can start, and what comes after it. Only what somebody can work on is in it. */
function ordered(tasks: Task[], relations: Relations): TaskSection[] {
  const work = tasks.filter((task) => !isClosed(task.state) && !isHolder(relations, task))
  const isBusy = (task: Task) => task.state === 'doing' || task.session_ids.length > 0
  const steps = stepsOf(relations)
  const line = (task: Task): TaskLine => ({ task, after: task.blocked_by, frees: waitingFor(relations, task.key).length })
  const open = work.filter((task) => !isBusy(task) && task.state !== 'later')
  return [
    { id: 'busy', title: 'In progress', lines: work.filter(isBusy).map(line) },
    ...STEPS.map((title, step) => ({ id: `step ${step}`, title, lines: open.filter((task) => Math.min(steps(task), STEPS.length - 1) === step).map(line) })),
    { id: 'put off', title: 'Put off for later', lines: work.filter((task) => !isBusy(task) && task.state === 'later').map(line) },
  ]
}

interface Arranged {
  board: TaskBoard
  tasks: Task[]
  relations: Relations
  facets: Facet[]
  search: TasksSearch
  /** The filter as it is typed, which the address follows. */
  words: string
  folded: ReadonlySet<string>
}

/** The tickets as the address asks for them, in sections that are not empty. */
export function arrange({ board, tasks, relations, facets, search, words, folded }: Arranged): TaskSection[] {
  const sort = sortsOf(board).some(({ value }) => value === search.sort) ? search.sort! : 'urgent'
  const all = [...tasks].sort(comparer(sort, board, relations))
  const isChosen = chosenBy(search, relations)
  const typed = words.trim()
  const wanted = all.filter((task) => isChosen(task) && (!typed || matches(task, typed)))
  const sections =
    search.view === 'tree' ? tree(all, wanted, relations, board, folded) : search.view === 'order' ? ordered(wanted, relations) : grouped(wanted, search.group, facets)
  return sections.filter((section) => section.lines.length > 0)
}

/** Whether the order can lack something: a ticket that is not listed, or one that the source did not name. */
export const isOrderPartial = (tasks: Task[], isTruncated: boolean) => isTruncated || tasks.some((task) => task.more?.includes('depends_on'))
