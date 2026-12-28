import { test, expect, type Page } from '@playwright/test'
import { claudeTalk, needsPermission } from './chat-talk'
import { authenticate, inTerminal, kill, launch, loadState } from './helpers'

// The look in a real browser: the dock on every page, the amber light only while something needs the
// user, the latest output of a session, and the palette of the configuration.

const dock = (page: Page, isMobile: boolean) => page.getByRole('navigation', { name: isMobile ? 'Mobile primary' : 'Primary', exact: true })
const pane = (page: Page, id: string) => page.getByRole('main').locator(`[data-session="${id}"]`)

test('a session shows what its agent did last, and an amber light once it waits', async ({ page }) => {
  const talk = await claudeTalk()
  await authenticate(page)
  await expect(page.locator('[data-needs-you]')).toHaveCount(0)
  await expect(pane(page, talk.id).locator('[data-latest]')).toHaveCount(0)

  talk.user('Fix the totals.')
  talk.agent('The totals are **rounded** twice.')
  await expect(pane(page, talk.id).locator('[data-latest]')).toHaveText('The totals are rounded twice.')

  needsPermission(talk)
  await expect(page.locator('[data-needs-you]')).toHaveCount(1)
  await expect(page.getByText(/sessions? needs? you\./i).first()).toBeVisible()
  await expect(pane(page, talk.id)).toHaveClass(/glass-amber/)
  await kill(talk.id)
  await expect(page.locator('[data-needs-you]')).toHaveCount(0)
})

test('the dock is on every page, inside the screen, and never over the end of the list', async ({ page, isMobile }) => {
  const sessions = []
  for (let i = 0; i < 6; i++) sessions.push(await launch('shell', `dock ${i}`))
  const { baseURL } = await authenticate(page)
  await expect(dock(page, isMobile).getByRole('link', { name: 'Sessions' })).toHaveAttribute('aria-current', 'page')
  await expect(pane(page, sessions[0].id)).toBeVisible()
  const { width, height } = page.viewportSize()!
  const box = (await dock(page, isMobile).boundingBox())!
  expect(box.x).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(width)
  expect(box.y + box.height).toBeLessThanOrEqual(height)

  await page.locator('main').evaluate((main) => main.scrollTo(0, main.scrollHeight))
  const ends = await page.locator('main [data-session]').evaluateAll((all) => Math.max(...all.map((el) => el.getBoundingClientRect().bottom)))
  expect(ends).toBeLessThanOrEqual(box.y)

  if (!isMobile) {
    // From a terminal, which has the dock in the header, to another session.
    await inTerminal(page, sessions[0])
    await page.goto(`${baseURL}/sessions/${sessions[0].id}`)
    await expect(page.locator('.xterm')).toBeVisible()
    const inHeader = (await dock(page, false).boundingBox())!
    expect(inHeader.y + inHeader.height).toBeLessThanOrEqual((await page.locator('main').boundingBox())!.y)
    await page.getByRole('button', { name: /^Live now/ }).click()
    await page.getByRole('menuitem', { name: /^(?!Close ).*dock 3/ }).click()
    await expect(page).toHaveURL(new RegExp(sessions[3].id))
  }
  for (const { id } of sessions) await kill(id)
})

test('the dock with every page in it is inside the narrowest phone', async ({ page, isMobile }) => {
  test.skip(!isMobile, 'a desktop has room')
  await page.setViewportSize({ width: 360, height: 740 })
  await page.route('**/api/healthz', async (route) => {
    const answer = await route.fetch()
    await route.fulfill({ json: { ...((await answer.json()) as object), tasks: 'jira', editor: { installed: true, running: false } } })
  })
  await authenticate(page)
  await expect(dock(page, true).getByRole('link')).toHaveText(['Sessions', 'Tasks', 'Editor', 'Settings'])
  const box = (await page.getByRole('button', { name: 'New session' }).boundingBox())!
  expect((await dock(page, true).boundingBox())!.x).toBeGreaterThanOrEqual(0)
  expect(box.x + box.width).toBeLessThanOrEqual(360)
})

test('a new session can be started from any page with a dock', async ({ page }) => {
  await page.goto(loadState().baseURL + '/none/such')
  await page.getByRole('button', { name: 'New session' }).click()
  await expect(page.getByRole('dialog').getByLabel('Agent')).toBeVisible()
})

test.describe('the palette', () => {
  test.use({ serviceWorkers: 'block' })

  test('comes from the daemon, and is there from the first paint of the next visit', async ({ page }) => {
    const html = page.locator('html')
    const background = () => page.locator('.atmosphere').first().evaluate((el) => getComputedStyle(el).backgroundColor)
    await authenticate(page)
    await expect(html).toHaveAttribute('data-palette', 'fern')
    const fern = await background()
    await page.route('**/api/healthz', async (route) => {
      const answer = await route.fetch()
      await route.fulfill({ json: { ...((await answer.json()) as object), palette: 'iris' } })
    })
    await page.reload()
    await expect(html).toHaveAttribute('data-palette', 'iris')
    expect(await background()).not.toBe(fern)
    await page.unrouteAll()
    await page.route('**/api/healthz', () => undefined)
    await page.reload()
    await expect(html).toHaveAttribute('data-palette', 'iris')
  })

  test('a neutral palette has no tint behind the page and no leaves', async ({ page }) => {
    await authenticate(page)
    await page.route('**/api/healthz', async (route) => {
      const answer = await route.fetch()
      await route.fulfill({ json: { ...((await answer.json()) as object), palette: 'paper' } })
    })
    await page.reload()
    await expect(page.locator('html')).toHaveAttribute('data-palette', 'paper')
    await expect(page.locator('.atmosphere').first()).toHaveCSS('background-color', /^rgb\((\d+), \1, \1\)$/)
    await expect(page.locator('.canopy-leaves').first()).toBeHidden()
  })
})
