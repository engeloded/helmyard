import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { bulkChanges, offersOf, shownValue, shownValues } from '../lib/tasks/fields'
import { arrange, foldOf, isOrderPartial, sortsOf } from '../lib/tasks/arrange'
import { asksForClosed, facetsOf, groupings, wordsFor } from '../lib/tasks/facets'
import { chainOf, relate } from '../lib/tasks/relations'
import { parseTasksSearch, toggled, type TasksSearch } from '../lib/tasks/search'
import type { Task } from '../api/tasks'
import { boardOf, detailOf, field, taskOf } from './tasksWorld'

describe('the pages of tickets', () => {
  it('know no source by name', () => {
    const src = join(import.meta.dirname, '..')
    const inside = (dir: string) => readdirSync(join(src, dir), { encoding: 'utf8' }).filter((name) => /\.tsx?$/.test(name)).map((name) => join(dir, name))
    const files = [...inside('components/tasks'), ...inside('lib/tasks'), ...inside('hooks').filter((name) => name !== join('hooks', 'usePulls.ts')), 'api/tasks.ts', 'routes/pages/TasksPage.tsx', 'routes/pages/TasksRoute.tsx']
    expect(files.length).toBeGreaterThan(15)
    expect(files.filter((file) => /jira|github|builtin|sessionbay tasks/i.test(readFileSync(join(src, file), 'utf8')))).toEqual([])
  })
})

describe('parseTasksSearch', () => {
  it('keeps what is valid and drops the rest', () => {
    const where = { is: ['ready'], 'labels:area': ['area:web', 'area:web', 3, ''], status: 'Open', type: [] }
    expect(parseTasksSearch({ board: 'b', ticket: 'o/r#12', q: ' x ', group: 'type', sort: 'newest', view: 'tree', closed: 'true', every: true, where })).toEqual({
      board: 'b', ticket: 'o/r#12', q: 'x', group: 'type', sort: 'newest', view: 'tree', closed: true, every: true, where: { is: ['ready'], 'labels:area': ['area:web', '3'] },
    })
    expect(parseTasksSearch({ board: ['b'], ticket: '', group: 'state', sort: 'urgent', view: 'list', closed: 'no', where: ['x'], other: 1 })).toEqual({})
  })

  it('puts a filter in and takes it out', () => {
    const once = toggled({ board: 'b' }, 'type', 'Bug')
    expect(once).toEqual({ board: 'b', where: { type: ['Bug'] } })
    expect(parseTasksSearch({ ...toggled(once, 'type', 'Bug') })).toEqual({ board: 'b' })
  })
})

const ref = (key: string) => ({ key })
const world = (tasks: Task[], board = boardOf()) => {
  const relations = relate(tasks)
  const facets = facetsOf(board, tasks, relations)
  const see = (search: TasksSearch = {}, folded: string[] = [], words = '') =>
    arrange({ board, tasks, relations, facets, search, words, folded: new Set(folded) }).map(({ title, lines }) => [title, lines.map(({ task, depth, isPassed }) => `${'>'.repeat(depth ?? 0)}${task.key}${isPassed ? '?' : ''}`).join(' ')])
  return { relations, facets, see }
}

describe('the list', () => {
  const urgent = { name: 'High', rank: 1 }
  const { see, facets } = world([
    taskOf('A-10', { created: '2026-01-02', labels: ['area:web', 'red'] }), taskOf('A-9', { created: '2026-01-01T10:00:00Z', labels: ['area:api', 'area:web'] }), taskOf('A-1', { priority: urgent, type: 'Bug' }),
    taskOf('A-3', { state: 'done' }), taskOf('A-4', { blocked_by: [ref('A-7')] }), taskOf('A-7'),
  ])

  it('has the most urgent first, then the most waited for, then the oldest, and no empty group', () => {
    expect(see()).toEqual([['To do', 'A-1 A-7 A-9 A-10 A-4'], ['Done', 'A-3']])
    expect(see({ sort: 'newest', group: 'none' })).toEqual([['All tickets', 'A-10 A-9 A-1 A-3 A-4 A-7']])
    expect(see({ sort: 'number', group: 'none' })).toEqual([['All tickets', 'A-1 A-3 A-4 A-7 A-9 A-10']])
  })

  it('groups by what the tickets have, each ticket once', () => {
    expect(groupings(facets).map(({ id }) => id)).toEqual(['status', 'type', 'priority', 'labels', 'labels:area'])
    expect(see({ group: 'priority' })).toEqual([['High', 'A-1'], ['No priority', 'A-7 A-9 A-10 A-3 A-4']])
    expect(see({ group: 'labels:area' })).toEqual([['web', 'A-10'], ['web, api', 'A-9'], ['No area', 'A-1 A-7 A-3 A-4']])
    expect(see({ group: 'no such' })).toEqual(see())
  })

  it('groups by what holds the tickets, also where two have the same name', () => {
    const { see } = world([taskOf('E-1', { title: 'Shop', is_epic: true }), taskOf('E-2', { title: 'Shop', is_epic: true }), taskOf('A-1', { parent: 'E-1' }), taskOf('A-2', { parent: 'E-2' }), taskOf('A-3', { parent: 'E-2' }), taskOf('A-4', { parent: 'X-1' })])
    expect(see({ group: 'parent', sort: 'number' })).toEqual([['Shop', 'A-2 A-3'], ['Shop', 'A-1'], ['X-1', 'A-4'], ['No epic', 'E-1 E-2']])
    expect(world([taskOf('A-1', { parent: 'X-1' }), taskOf('A-2', { parent: 'X-2' })]).see({ group: 'parent' })).toEqual([['X-1', 'A-1'], ['X-2', 'A-2']])
  })

  it('sorts by size only where the board has sizes', () => {
    const board = boardOf({ fields: [field('effort', 'choice', { values: ['S', 'M', 'L'] })] })
    expect(sortsOf(boardOf()).some(({ value }) => value === 'small')).toBe(false)
    expect(world([taskOf('A-1', { extra: { effort: ['L'] } }), taskOf('A-2'), taskOf('A-3', { extra: { effort: ['S'] } })], board).see({ sort: 'small' })).toEqual([['To do', 'A-3 A-1 A-2']])
  })
})

describe('the filters', () => {
  const tasks = [
    taskOf('E-1', { is_epic: true, title: 'Shop' }), taskOf('A-1', { parent: 'E-1', labels: ['red'] }), taskOf('A-2', { parent: 'A-1', labels: ['red', 'blue'] }),
    taskOf('A-3', { blocked_by: [ref('A-4')] }), taskOf('A-4', { session_ids: ['s'], people: ['Mira'] }), taskOf('A-5', { extra: { component: ['web'] }, state: 'later', status: 'Doing' }),
  ]
  const { see, facets } = world(tasks)
  const keys = (search: TasksSearch) => see({ group: 'none', sort: 'number', ...search })[0]?.[1]

  it('offers what the tickets have, with how many', () => {
    expect(facets.map(({ name, values }) => `${name}: ${values.map(({ label, count }) => `${label} ${count}`).join(', ')}`)).toEqual([
      'Work: Ready to start 1, Blocked 1, Has a session 1, In no epic 3', 'Status: Open 5, Doing 1, Shut 0', 'Epic: Shop 1, Title of A-1 1',
      'Component: web 1', 'Assignees: Mira 1', 'Labels: red 2, blue 1',
    ])
  })

  it('takes one of the values of a facet, and all facets', () => {
    expect(keys({ where: { labels: ['red', 'blue'] } })).toBe('A-1 A-2')
    expect(keys({ where: { labels: ['red', 'blue'] }, every: true })).toBe('A-2')
    expect(world([taskOf('A-1', { labels: ['area:web'] })]).see({ where: { 'labels:area': ['area:web', 'area:api'] }, every: true })).toHaveLength(1)
    expect(toggled({ where: { labels: ['red', 'blue'] }, every: true }, 'labels', 'red').every).toBeUndefined()
    expect(keys({ where: { labels: ['red'], is: ['ready'] } })).toBe('A-2')
    expect(keys({ where: { parent: ['E-1'] } })).toBe('A-1 A-2 E-1')
    expect(keys({ where: { is: ['blocked', 'session'] } })).toBe('A-3 A-4')
    expect(keys({ where: { component: ['web'] } })).toBe('A-5')
    expect(keys({ where: { chain: ['A-3'] } })).toBe('A-3 A-4')
    expect(keys({ where: { is: ['constructor'] } })).toBeUndefined()
  })

  it('names what is chosen, also what no ticket has', () => {
    expect(['parent', 'is', 'chain', 'gone'].map((id, at) => wordsFor(facets, id, ['E-1', 'ready', 'A-3', 'x'][at]))).toEqual(['Epic: Shop', 'Ready to start', 'Chain of A-3', 'Gone: x'])
  })

  it('asks for closed tickets when one of their statuses is chosen', () => {
    expect([{}, { closed: true as const }, { where: { status: ['Open'] } }, { where: { status: ['Shut'] } }].map((search) => Boolean(asksForClosed(boardOf(), search)))).toEqual([false, true, false, true])
  })
})

describe('the tree', () => {
  const tasks = [
    taskOf('I-1', { title: 'Initiative' }), taskOf('E-1', { parent: 'I-1', is_epic: true }), taskOf('A-1', { parent: 'E-1' }), taskOf('A-2', { parent: 'E-1' }), taskOf('A-3', { parent: 'A-2', title: 'Deep' }),
    taskOf('A-4'), taskOf('A-5', { parent: 'X-9' }), taskOf('E-2', { is_epic: true }),
  ]
  const { see } = world(tasks)

  it('has any number of levels, and every ticket once', () => {
    expect(see({ view: 'tree' })).toEqual([['Tree', 'E-2 I-1 >E-1 >>A-1 >>A-2 >>>A-3'], ['Epic not listed', 'A-5'], ['In no epic', 'A-4']])
  })

  it('folds a branch, and keeps what leads to a ticket that the filter leaves', () => {
    expect(see({ view: 'tree' }, [foldOf('E-1')])[0][1]).toBe('E-2 I-1 >E-1')
    expect(see({ view: 'tree' }, [], 'deep')).toEqual([['Tree', 'I-1? >E-1? >>A-2? >>>A-3']])
  })

  it('shows those that hold each other', () => {
    expect(world([taskOf('A-1', { parent: 'A-2' }), taskOf('A-2', { parent: 'A-1' })]).see({ view: 'tree' })).toEqual([['Tree', 'A-1 >A-2']])
  })
})

describe('the order', () => {
  it('says what can start and what comes after it', () => {
    const { see } = world([
      taskOf('E-1', { is_epic: true }), taskOf('A-1', { parent: 'E-1' }), taskOf('A-2', { blocked_by: [ref('A-1')] }), taskOf('A-3', { blocked_by: [ref('A-2'), ref('A-1')] }),
      taskOf('A-4', { blocked_by: [ref('A-3')] }), taskOf('A-5', { blocked_by: [ref('A-4')] }), taskOf('A-6', { state: 'doing' }), taskOf('A-7', { state: 'later' }), taskOf('A-8', { state: 'done' }),
      taskOf('A-9', { more: ['depends_on'] }), taskOf('A-10', { blocked_by: [ref('elsewhere')] }),
    ])
    expect(see({ view: 'order' })).toEqual([['In progress', 'A-6'], ['Ready to start', 'A-1'], ['After those', 'A-2 A-9 A-10'], ['Then', 'A-3'], ['Later still', 'A-4 A-5'], ['Put off for later', 'A-7']])
  })

  it('ends where tickets wait for each other', () => {
    const { see, relations } = world([taskOf('A-1', { blocked_by: [ref('A-2')] }), taskOf('A-2', { blocked_by: [ref('A-1')] })])
    expect(see({ view: 'order' }).map(([, keys]) => keys).join(' ').split(' ').sort()).toEqual(['A-1', 'A-2'])
    expect([...chainOf(relations, 'A-1')].sort()).toEqual(['A-1', 'A-2'])
  })

  it('knows when something is missing', () => {
    expect([isOrderPartial([taskOf('A-1')], false), isOrderPartial([], true), isOrderPartial([taskOf('A-1', { more: ['depends_on'] })], false)]).toEqual([false, true, true])
  })
})

describe('fields', () => {
  it('changes only those that are not so already, and lists one entry each', () => {
    const [a, b] = [taskOf('A-1', { labels: ['red'], status: 'Shut' }), taskOf('A-2')]
    const [status, labels] = [field('status', 'choice'), field('labels', 'list')]
    expect(bulkChanges([a, b], status, 'set', 'Shut')).toEqual([{ key: 'A-2', field: 'status', from: 'Open', to: 'Shut' }])
    expect(bulkChanges([a, b], labels, 'add', 'red')).toEqual([{ key: 'A-2', field: 'labels', add: 'red' }])
    expect(bulkChanges([a, b], labels, 'remove', 'red')).toEqual([{ key: 'A-1', field: 'labels', remove: 'red' }])
  })

  it('tells a label that only looks the same apart, and asks where not all are shown', () => {
    const [a, b, c] = [taskOf('A-1', { labels: ['stop'], names: { labels: { stop: 'stop!' } } }), taskOf('A-2', { labels: ['x'], more: ['labels'] }), taskOf('A-3')]
    const labels = field('labels', 'list')
    expect(bulkChanges([a, b, c], labels, 'remove', 'stop')).toEqual([{ key: 'A-1', field: 'labels', remove: 'stop!' }, { key: 'A-2', field: 'labels', remove: 'stop!' }])
    // Two that look the same: nobody can say which is meant.
    expect(bulkChanges([a, taskOf('A-4', { labels: ['stop'] })], labels, 'remove', 'stop')).toEqual([])
    expect(bulkChanges([a], labels, 'add', 'stop')).toEqual([{ key: 'A-1', field: 'labels', add: 'stop' }])
    expect(offersOf(boardOf(), 'labels', [a])).toEqual(['red', 'blue'])
    expect(offersOf(boardOf(), 'labels', [a], 'remove')).toEqual(['stop'])
  })

  it('shows the fields that only one source has', () => {
    const task = detailOf(taskOf('A-1', { extra: { effort: ['M'] }, type: 'Bug', priority: { name: 'P1', rank: 1 } }), { depends_on: [{ key: 'A-2', entry: 'A-2 (first)' }, { key: '', entry: 'a review' }] })
    expect(['effort', 'type', 'priority', 'none'].map((id) => shownValue(task, id))).toEqual(['M', 'Bug', 'P1', ''])
    expect(shownValues(task, 'depends_on')).toEqual([{ entry: 'A-2 (first)', label: 'A-2' }, { entry: 'a review', label: 'a review' }])
    expect(offersOf(boardOf(), 'labels', [taskOf('A-1', { labels: ['green', 'red'] })])).toEqual(['red', 'blue', 'green'])
  })
})
