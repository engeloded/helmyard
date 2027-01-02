import { describe, expect, it } from 'vitest'
import type { Pull } from '../api/types'
import { countWords, matches, notesOf, pullDetailHref, pullPage, pullSections, stateWords } from '../lib/pulls'

const pull = (more: Partial<Pull> = {}): Pull => ({
  id: 'PR_1', role: 'mine', repo: 'acme/shop', number: 12, title: 'Add a cart', branch: 'feat/cart', base: 'main',
  draft: false, auto_merge: false, group: 'waiting', updated_at: '2026-03-04T10:00:00Z', ...more,
})
const checks = (more: Partial<NonNullable<Pull['checks']>> = {}) => ({ total: 14, passed: 7, failed: 2, running: 5, ...more })

describe('how a pull request stands', () => {
  it.each<[Partial<Pull>, string]>([
    [{ group: 'failed', checks: checks() }, '2 of 14 failed, 5 still running'],
    [{ group: 'failed', checks: checks({ running: 0, more: true }) }, '2 of at least 14 failed'],
    [{ group: 'failed', checks: checks({ failed: 0, running: 0, stopped: 1 }) }, '1 of 14 was cancelled or never finished'],
    [{ group: 'running', checks: checks() }, '9 of 14 done'],
    [{ group: 'running' }, 'Checks are running'],
    [{ group: 'ready', checks: checks({ total: 14 }) }, '14 checks passed'],
    [{ group: 'ready', checks: checks({ total: 1 }) }, '1 check passed'],
    [{ group: 'ready', checks: checks({ total: 0 }) }, 'No checks'],
    [{ reason: 'queued' }, 'In the merge queue'],
    [{ reason: 'checking' }, 'GitHub is still working it out'],
    [{ reason: 'draft' }, 'Draft'],
    [{ reason: 'conflict' }, 'Conflicts with main'],
    [{ reason: 'changes' }, 'Changes are requested'],
    [{ reason: 'maintainer' }, 'Passed, waits for a maintainer'],
    [{ reason: 'behind' }, 'Checks passed, but it is behind main'],
    [{ reason: 'review' }, 'Needs a review'],
    [{ reason: 'unstable' }, 'Can be merged, but GitHub counts a check as not passed'],
    [{ reason: 'blocked' }, 'A rule of the repository holds it'],
    [{ role: 'review', author: 'someone' }, 'someone asks for your review'],
    [{ role: 'review' }, 'Your review is asked for'],
  ])('%j says %s', (more, words) => expect(stateWords(pull(more))).toBe(words))

  it('adds what else holds for it', () => {
    expect(notesOf(pull({ notes: ['conflict', 'mergeable', 'newer'], auto_merge: true }))).toEqual(['Conflicts with main', 'Can be merged anyway', 'Merges by itself'])
    expect(notesOf(pull())).toEqual([])
  })
})

describe('the sections', () => {
  const items = [
    pull({ id: 'a', group: 'waiting' }),
    pull({ id: 'b', group: 'failed', updated_at: '2026-03-04T09:00:00Z' }),
    pull({ id: 'c', group: 'failed', updated_at: '2026-03-04T11:00:00Z', title: 'Fix search', branch: 'fix/search', number: 31 }),
    pull({ id: 'd', role: 'review', group: undefined }),
  ]
  it('come in the order of what can be done, the latest change first, empty ones left out', () => {
    expect(pullSections(items).map((s) => [s.key, s.pulls.map((p) => p.id)])).toEqual([['failed', ['c', 'b']], ['waiting', ['a']], ['review', ['d']]])
  })
  it('filter by title, repository, branch and number', () => {
    for (const text of ['SEARCH', 'fix/se', '#31']) expect(pullSections(items, text).flatMap((s) => s.pulls.map((p) => p.id))).toEqual(['c'])
    expect(matches(pull(), 'acme')).toBe(true)
    expect(pullSections(items, 'nothing')).toEqual([])
  })
})

it('counts what there is', () => {
  expect(countWords({ failed: 2, ready: 0, running: 3, waiting: 4, review: 1 }).map((w) => w.text)).toEqual(['2 failed', '3 running', '1 to review'])
})

it('follows only an address of its own page', () => {
  expect(pullPage('/pulls?pr=PR_a%3D')).toBe('PR_a=')
  for (const other of [undefined, '/sessions/x', 'https://example.com/pulls?pr=a', '/pulls?pr=a&x=1', '/pulls?pr=%']) expect(pullPage(other)).toBeUndefined()
})

it('builds a native detail address only from an explicit GitHub pull request URL', () => {
  expect(pullDetailHref('https://github.com/acme/shop/pull/12/?x=1#check')).toBe('/pulls?pr=https%3A%2F%2Fgithub.com%2Facme%2Fshop%2Fpull%2F12')
  for (const url of [
    'javascript:alert(1)',
    'https://github.com.example.com/acme/shop/pull/12',
    'https://github.com@wrong.example/acme/shop/pull/12',
    'https://github.com/acme/../pull/12',
    'https://github.com/acme/shop/pull/12/files',
    'https://github.com/acme/shop/issues/12',
  ]) expect(pullDetailHref(url)).toBeUndefined()
})
