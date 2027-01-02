import * as fs from 'node:fs'
import * as path from 'node:path'
import type { E2EState } from '../e2e/state'

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString()

type Check = [name: string, conclusion: string | null]

function pull(number: number, project: string, title: string, branch: string, mergeStateStatus: string, checks: Check[]) {
  const repository = `demo-workshop/${project}`
  return {
    id: `PR_demo_${number}`,
    number,
    title,
    state: 'OPEN',
    isDraft: false,
    updatedAt: ago(number),
    headRefName: branch,
    headRefOid: `demo-head-${number}`,
    baseRefName: 'main',
    url: `https://github.com/${repository}/pull/${number}`,
    repository: { nameWithOwner: repository, viewerPermission: 'WRITE' },
    author: { login: 'someone' },
    mergeable: 'MERGEABLE',
    mergeStateStatus,
    latestOpinionatedReviews: { nodes: [] },
    commits: {
      nodes: [{ commit: { statusCheckRollup: { state: 'PENDING', contexts: {
        totalCount: checks.length,
        nodes: checks.map(([name, conclusion]) => ({
          __typename: 'CheckRun',
          name,
          status: conclusion ? 'COMPLETED' : 'IN_PROGRESS',
          conclusion,
          startedAt: ago(number),
          detailsUrl: `https://ci.example.com/${name}`,
        })),
      } } } }],
    },
  }
}

/** The real Pull requests page, with the same offline gh stand-in as the browser tests. */
export function fakePulls({ root, home }: E2EState) {
  const data = path.join(root, 'github.json')
  const fake = path.resolve(import.meta.dirname, '../e2e/fake-gh.py')
  const pulls = [
    pull(12, 'bakery-orders', 'Show holiday opening hours', 'feat/holiday-hours', 'BLOCKED', [['lint', 'SUCCESS'], ['phone checks', 'FAILURE']]),
    pull(18, 'recipe-box', 'Scale recipes for more guests', 'feat/scale-recipes', 'CLEAN', [['lint', 'SUCCESS'], ['unit', 'SUCCESS'], ['browser', 'SUCCESS']]),
    pull(23, 'trail-map', 'Save map tiles for the trail', 'feat/offline-tiles', 'BLOCKED', [['lint', 'SUCCESS'], ['browser', null]]),
  ]
  const reviews = [{
    id: 'PR_demo_review', number: 7, title: 'Make refunds safe to retry', isDraft: false, updatedAt: ago(9),
    url: 'https://github.com/demo-workshop/bike-shop/pull/7', headRefName: 'fix/refund-retries', baseRefName: 'main',
    repository: { nameWithOwner: 'demo-workshop/bike-shop' }, author: { login: 'teammate' },
  }]
  fs.writeFileSync(data, JSON.stringify({ pulls, reviews }))
  fs.writeFileSync(path.join(home, '.local/bin/gh'), `#!/bin/sh\nexec python3 "${fake}" "${data}"\n`, { mode: 0o755 })
}
