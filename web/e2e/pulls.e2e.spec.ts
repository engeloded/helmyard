import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { authenticate, daemonApi, launch } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'
import { panes, tabs } from './tabs'

// The pull requests of GitHub, against a daemon of its own and the fake gh of the run (fake-gh.py):
// GitHub stays on for it, and its bells would be there for the specs after this one. All names are
// made up.

test.use({ storageState: { cookies: [], origins: [] } })

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined

test.beforeAll(async () => {
  shared = process.env[STATE_ENV]
  run = await makeRun(() => config())
})

test.afterAll(async () => {
  try {
    await run?.teardown()
  } finally {
    process.env[STATE_ENV] = shared
  }
})

const ago = (minutes: number) => new Date(Date.now() - minutes * 60_000).toISOString()

interface Made {
  id: string
  number: number
  title: string
  repo?: string
  branch?: string
  checks?: [string, string][]
  state?: string
  draft?: boolean
  decision?: string
  minutes?: number
  permission?: string
  mergeable?: string
}

/** A pull request as GitHub sends it. A check is its name and conclusion, "" while it runs. */
function pull({ id, number, title, repo = 'acme/shop', branch = 'feat/cart', checks = [], state = 'CLEAN', draft = false, decision, minutes = 30, permission = 'WRITE', mergeable = 'MERGEABLE' }: Made) {
  return {
    id, number, title, state: 'OPEN', isDraft: draft, updatedAt: ago(minutes), headRefName: branch, headRefOid: `head-${id}`, baseRefName: 'main',
    url: `https://github.com/${repo}/pull/${number}`, repository: { nameWithOwner: repo, viewerPermission: permission }, author: { login: 'someone' },
    mergeable, mergeStateStatus: state, reviewDecision: decision ?? null, isInMergeQueue: false, autoMergeRequest: null,
    latestOpinionatedReviews: { nodes: [] },
    commits: {
      nodes: [{ commit: { statusCheckRollup: checks.length ? { state: 'PENDING', contexts: { totalCount: checks.length, nodes: checks.map(([name, conclusion]) => ({
        __typename: 'CheckRun', name, status: conclusion ? 'COMPLETED' : 'IN_PROGRESS', conclusion: conclusion || null, startedAt: ago(20),
        detailsUrl: `https://ci.example.com/${name}`,
      })) } } : null } }],
    },
  }
}

const passing = (names: string[]) => names.map((name) => [name, 'SUCCESS'] as [string, string])

const review = {
  id: 'PR_review', number: 7, title: 'Translate the checkout into French', url: 'https://github.com/acme/website/pull/7', isDraft: false, updatedAt: ago(200),
  headRefName: 'i18n/fr', baseRefName: 'main', repository: { nameWithOwner: 'acme/website' }, author: { login: 'colleague' },
}

function world(cart: [string, string][], more: Record<string, unknown> = {}) {
  const pulls = [
    pull({ id: 'PR_cart', number: 12, title: 'Add a cart that keeps its items over a reload', checks: cart, state: 'BLOCKED', minutes: 4 }),
    pull({ id: 'PR_search', number: 31, title: 'Search finds products by their number', branch: 'fix/search-numbers', checks: [...passing(['lint', 'unit', 'build']), ['e2e-desktop', 'FAILURE'], ['e2e-phone', 'TIMED_OUT']], state: 'DIRTY', mergeable: 'CONFLICTING', minutes: 95 }),
    pull({ id: 'PR_login', number: 40, title: 'Log in with a passkey', branch: 'feat/passkeys', checks: passing(['lint', 'unit', 'build', 'e2e']), minutes: 18 }),
    pull({ id: 'PR_build', number: 44, title: 'Build the images only when their files changed', repo: 'acme/infrastructure', branch: 'ci/faster-images', checks: [...passing(['lint', 'plan', 'unit']), ['integration', ''], ['smoke', ''], ['deploy-preview', '']], state: 'BLOCKED', minutes: 2 }),
    pull({ id: 'PR_docs', number: 9, title: 'Explain how to restore a backup', repo: 'someone/notes', branch: 'docs/restore', checks: passing(['links']), state: 'BLOCKED', decision: 'REVIEW_REQUIRED', minutes: 1500 }),
    pull({ id: 'PR_draft', number: 45, title: 'Try a new layout for the product page', branch: 'experiment/layout', draft: true, state: 'DRAFT', checks: passing(['lint']), minutes: 3000 }),
    pull({ id: 'PR_up', number: 1310, title: 'Keep the order of the options of a flag', repo: 'vendor/cli', branch: 'fix/flag-order', checks: passing(['test', 'lint']), permission: 'READ', minutes: 5000 }),
  ]
  fs.writeFileSync(path.join(run.state.root, 'github.json'), JSON.stringify({ pulls, reviews: [review], ...more }))
}

const running: [string, string][] = [['lint', 'SUCCESS'], ['unit', ''], ['e2e', '']]
const broken: [string, string][] = [['lint', 'SUCCESS'], ['unit', 'FAILURE'], ['e2e', '']]
const repaired: [string, string][] = passing(['lint', 'unit', 'e2e'])

const shots = process.env.SESSIONBAY_SHOTS
/** A picture in the light and the dark, for who reviews the look. */
async function shot(page: Page, name: string) {
  if (!shots) return
  for (const scheme of ['light', 'dark'] as const) {
    await page.emulateMedia({ colorScheme: scheme })
    await page.waitForTimeout(600) // also for a sheet that slides in
    await page.screenshot({ path: `${shots}/${name}-${test.info().project.name}-${scheme}.png` })
  }
  await page.emulateMedia({ colorScheme: null })
}

const pullBells = async () => (await daemonApi().get<{ items: { page?: string; title: string }[] }>('/notifications')).items.filter((bell) => bell.page).map((bell) => bell.title)
/** Asks for a read, as often as the daemon takes one, until the section holds the row. */
async function reads(page: Page, section: string, id: string) {
  await expect(async () => {
    await daemonApi().post('/pulls/refresh')
    await expect(page.getByRole('region', { name: section }).locator(`[data-pull="${id}"]`)).toBeVisible({ timeout: 3000 })
  }).toPass({ timeout: 40_000 })
}
const sideways = (page: Page, of: string) => page.locator(of).first().evaluate((el) => el.scrollWidth - el.clientWidth)

test('pull request details open from rows, direct links and alerts', async ({ page, context, isMobile }) => {
  test.setTimeout(180_000)
  await context.addCookies(run.cookies)
  // The theme of the system, so that the pictures can be taken light and dark.
  await context.addInitScript(() => localStorage.setItem('sessionbay-theme', 'system'))
  if (isMobile) await page.setViewportSize({ width: 360, height: 740 })
  world(running)
  await authenticate(page)
  await expect(page.getByRole('link', { name: /^(Pull requests|PRs)$/ })).toHaveCount(0)

  await page.goto(run.state.baseURL + '/pulls')
  await expect(page.getByRole('button', { name: 'Turn on' })).toBeVisible()
  await shot(page, 'off')

  await page.goto(run.state.baseURL + '/settings/general')
  const card = page.getByRole('region', { name: 'GitHub pull requests' })
  await card.scrollIntoViewIfNeeded()
  await shot(page, 'settings')
  await card.getByRole('button', { name: 'Turn on' }).click()
  await expect(card.getByText('someone', { exact: true })).toBeVisible()
  await shot(page, 'settings-on')

  // A session that runs, so that Home has its usual shape around the line.
  await launch('claude', 'tidy the cart')
  await page.goto(run.state.baseURL + '/')
  const line = page.getByRole('link', { name: /^Pull requests:/ })
  await expect(line).toContainText('1 failed')
  await expect(line).toContainText('1 to review')
  await shot(page, 'home')
  await line.click()

  await expect(page.getByRole('heading', { level: 1, name: 'Pull requests' })).toBeVisible()
  await expect(page.getByRole('region', { name: 'Running' }).locator('[data-pull="PR_cart"]')).toContainText('1 of 3 done')
  await expect(page.getByRole('region', { name: 'Ready to merge' }).locator('[data-pull="PR_login"]')).toContainText('4 checks passed')
  await expect(page.getByRole('region', { name: 'For your review' })).toContainText('colleague asks for your review')
  await expect(page.getByRole('link', { name: 'e2e-phone' })).toHaveAttribute('href', 'https://ci.example.com/e2e-phone')
  expect(await sideways(page, 'main')).toBeLessThanOrEqual(0)
  expect(await pullBells()).toEqual([])
  await shot(page, 'pulls')
  if (shots && !isMobile) {
    await page.getByRole('region', { name: 'Failed' }).getByRole('listitem').first().hover({ position: { x: 600, y: 20 } })
    await shot(page, 'pulls-hover')
    await page.mouse.move(0, 0)
  }
  if (shots) {
    // The page scrolls inside itself, so all of it shows only in a taller window.
    const size = page.viewportSize()!
    await page.setViewportSize({ width: size.width, height: isMobile ? 1900 : 1500 })
    await shot(page, 'pulls-all')
    await page.setViewportSize(size)
  }

  const detail = page.getByRole('region', { name: 'Pull request details' })
  const filter = page.getByRole('searchbox', { name: 'Filter pull requests' })
  await filter.fill('acme/shop')
  await page.getByRole('link', { name: 'Log in with a passkey' }).click()
  await expect(detail.getByRole('heading', { name: 'Log in with a passkey' })).toBeVisible()
  await expect(detail).toContainText('feat/passkeys into main')
  await expect(detail).toContainText('4 passed')
  const listBox = (await filter.boundingBox())!
  const detailBox = (await detail.boundingBox())!
  if (isMobile) expect(detailBox.y + detailBox.height).toBeLessThan(listBox.y)
  else expect(listBox.x + listBox.width).toBeLessThan(detailBox.x)

  const search = page.getByRole('link', { name: 'Search finds products by their number' })
  await search.click()
  await expect(detail.getByRole('heading', { name: 'Search finds products by their number' })).toBeVisible()
  await expect(search).toHaveAttribute('aria-current', 'page')
  await expect(detail.getByRole('link', { name: 'e2e-phone' })).toHaveAttribute('href', 'https://ci.example.com/e2e-phone')
  await detail.getByRole('link', { name: 'Close details' }).click()
  await expect(detail).toHaveCount(0)
  await expect(filter).toHaveValue('acme/shop')
  await expect(search).toBeFocused()
  await expect(page.getByRole('link', { name: 'e2e-phone' })).toBeVisible()

  const uncached = 'https://github.com/acme/shop/pull/100'
  await page.goto(run.state.baseURL + '/pulls?pr=' + encodeURIComponent(uncached))
  await expect(detail.getByRole('heading', { name: 'acme/shop #100' })).toBeVisible()
  await expect(detail).toContainText('SessionBay has no cached details')
  const github = detail.getByRole('link', { name: 'Open on GitHub' })
  await context.route(uncached, (route) => route.fulfill({ body: 'GitHub fixture' }))
  const [popup] = await Promise.all([page.waitForEvent('popup'), github.click()])
  await expect(popup).toHaveURL(uncached)
  await popup.close()
  expect(await sideways(page, 'main')).toBeLessThanOrEqual(0)
  await detail.getByRole('link', { name: 'Close details' }).click()

  world(broken)
  await reads(page, 'Failed', 'PR_cart')
  await expect.poll(pullBells, { timeout: 15_000 }).toEqual(['Checks failed: acme/shop #12'])

  await page.goto(run.state.baseURL + '/')
  await page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
  const sheet = page.getByRole('dialog')
  await expect(sheet.getByRole('link', { name: /Checks failed: acme\/shop #12/ })).toBeVisible()
  await shot(page, 'bell')
  await sheet.getByRole('link', { name: /Checks failed/ }).click()
  await expect(page).toHaveURL(/\/pulls\?pr=PR_cart$/)
  await expect(detail.getByRole('heading', { name: 'Add a cart that keeps its items over a reload' })).toBeVisible()
  await expect(page.locator('[data-pull="PR_cart"]')).toHaveAttribute('data-chosen', 'true')
  await shot(page, 'pulls-chosen')

  await detail.getByRole('link', { name: 'Close details' }).click()
  await page.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
  await sheet.getByRole('link', { name: /Checks failed/ }).click()
  await expect(sheet).toHaveCount(0)
  await expect(detail.getByRole('heading', { name: 'Add a cart that keeps its items over a reload' })).toBeVisible()

  world(repaired)
  await reads(page, 'Waiting', 'PR_cart')
  await expect.poll(pullBells, { timeout: 15_000 }).toEqual([])

  world(repaired, { logged_out: true })
  await expect(async () => {
    await daemonApi().post('/pulls/refresh')
    await expect(page.getByRole('alert')).toContainText('gh is not logged in', { timeout: 3000 })
  }).toPass({ timeout: 40_000 })
  await expect(page.locator('[data-pull="PR_login"]')).toBeVisible()
  expect(await sideways(page, 'main')).toBeLessThanOrEqual(0)
  await shot(page, 'pulls-problem')

  if (!isMobile) {
    await page.getByRole('link', { name: 'Log in with a passkey' }).click({ button: 'right' })
    await page.getByRole('menuitem', { name: 'Split right' }).click()
    await expect(panes(page)).toHaveCount(2)
    const right = panes(page).last().frameLocator('iframe')
    const rightDetail = right.getByRole('region', { name: 'Pull request details' })
    await expect(rightDetail.getByRole('heading', { name: 'Log in with a passkey' })).toBeVisible()
    await rightDetail.getByRole('button', { name: 'Open pull request in workspace' }).click()
    await right.getByRole('menuitem', { name: 'Open in new tab' }).click()
    await expect(tabs(page)).toHaveCount(2)
    const tab = panes(page).frameLocator('iframe')
    await expect(tab.getByRole('region', { name: 'Pull request details' }).getByRole('heading', { name: 'Log in with a passkey' })).toBeVisible()

    // A bare PR list address replaces the saved detail after the workspace is restored.
    await page.goto(run.state.baseURL + '/pulls')
    await expect(tab.getByRole('searchbox', { name: 'Filter pull requests' })).toBeVisible()
    await expect(page).toHaveURL(run.state.baseURL + '/pulls')
    await expect(tab.getByRole('region', { name: 'Pull request details' })).toHaveCount(0)
  }
})
