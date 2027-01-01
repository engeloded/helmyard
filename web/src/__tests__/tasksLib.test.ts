import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, it, expect } from 'vitest'
import { bulkChanges, offersOf, shownValue, shownValues } from '../lib/tasks/fields'
import { groupTasks } from '../lib/tasks/groups'
import { parseTasksSearch } from '../lib/tasks/search'
import { boardOf, detailOf, field, taskOf } from './tasksWorld'

describe('the pages of tickets', () => {
  it('know no source by name', () => {
    const src = join(import.meta.dirname, '..')
    const inside = (dir: string) => readdirSync(join(src, dir), { encoding: 'utf8' }).filter((name) => /\.tsx?$/.test(name)).map((name) => join(dir, name))
    const files = [...inside('components/tasks'), ...inside('lib/tasks'), ...inside('hooks'), 'api/tasks.ts', 'routes/pages/TasksPage.tsx', 'routes/pages/TasksRoute.tsx']
    expect(files.length).toBeGreaterThan(15)
    expect(files.filter((file) => /jira|github|builtin|helmyard tasks/i.test(readFileSync(join(src, file), 'utf8')))).toEqual([])
  })
})

describe('parseTasksSearch', () => {
  it('keeps what is valid and drops the rest', () => {
    expect(parseTasksSearch({ board: 'b', ticket: 'o/r#12', q: ' x ', group: 'epic', view: 'columns', closed: 'true' })).toEqual({
      board: 'b', ticket: 'o/r#12', q: 'x', group: 'epic', view: 'columns', closed: true,
    })
    expect(parseTasksSearch({ board: ['b'], ticket: '', group: 'state', view: 'x', closed: 'no', other: 1 })).toEqual({})
  })
})

describe('groupTasks', () => {
  const urgent = { name: 'High', rank: 1 }
  const items = [
    taskOf('A-10', { updated: '2026-01-01' }), taskOf('A-9', { updated: '2026-01-01' }), taskOf('A-1', { priority: urgent }),
    taskOf('A-3', { state: 'done' }), taskOf('A-5', { is_epic: true, title: 'Whole' }), taskOf('A-6', { parent: 'A-5' }), taskOf('A-7', { parent: 'X-1' }),
  ]
  const keys = (by: 'state' | 'epic' | 'priority', words = '') => groupTasks(items, words, by).map((g) => [g.title, g.items.map((t) => t.key)])

  it('has the most urgent first, then the newest, and no empty group', () => {
    expect(keys('state')).toEqual([['To do', ['A-1', 'A-9', 'A-10', 'A-5', 'A-6', 'A-7']], ['Done', ['A-3']]])
    expect(keys('priority')).toEqual([['High', ['A-1']], ['No priority', ['A-9', 'A-10', 'A-3', 'A-5', 'A-6', 'A-7']]])
  })

  it('has every ticket once below its epic, also one that is not in the list', () => {
    expect(keys('epic')).toEqual([['Whole', ['A-6']], ['X-1', ['A-7']], ['No epic', ['A-1', 'A-9', 'A-10', 'A-3']]])
    expect(groupTasks(items, 'A-6', 'epic').map((g) => g.epic?.key)).toEqual(['A-5'])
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
    expect(bulkChanges([a, b, c], labels, 'remove', 'stop')).toEqual([{ key: 'A-1', field: 'labels', remove: 'stop!' }, { key: 'A-2', field: 'labels', remove: 'stop' }])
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
