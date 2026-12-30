import { test, expect } from '@playwright/test'
import { start } from './model-talk'
import { openSessionList, authenticate, daemonApi, hasTmux, kill, launch, loadState, type SessionRow, showTerminal } from './helpers'

// Sessions that are only a shell, and what the header does on a narrow screen with a mouse.

const idIn = (url: string) => new URL(url).pathname.split('/').pop()!

test('a shell is opened from the dialog and from a folder, and is its terminal', async ({ page, isMobile }) => {
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).click()
  const dialog = page.getByRole('dialog')
  await dialog.getByRole('button', { name: 'Shell', exact: true }).click()
  await dialog.getByLabel('Folder').fill(loadState().work)
  await dialog.getByLabel('Name').fill('only a shell')
  await dialog.getByRole('button', { name: 'Open shell' }).click()
  await expect(page).toHaveURL(/\/sessions\//)
  await expect(page.locator('.xterm')).toBeVisible()
  await expect(page.getByRole('group', { name: 'View' })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Chat', exact: true })).toHaveCount(0)
  const first = idIn(page.url())
  const { session } = await daemonApi().get<{ session: SessionRow & { harness: string } }>(`/sessions/${first}`)
  expect(session.harness).toBe('shell')
  expect(hasTmux(session.tmux_session)).toBe(true)

  await authenticate(page)
  await openSessionList(page)
  const pane = page.locator(`main [data-session="${first}"]`)
  await expect(pane.locator('[data-shell], .lucide-square-terminal')).toBeVisible()
  await expect(pane).toContainText('shell')
  if (isMobile) {
    await page.getByRole('button', { name: 'New session' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Shell', exact: true }).click()
    await page.getByRole('dialog').getByLabel('Folder').fill(loadState().work)
    await page.getByRole('dialog').getByRole('button', { name: 'Open shell' }).click()
  } else {
    await page.getByRole('button', { name: /^Open a shell in / }).first().click()
  }
  await expect(page).toHaveURL(/\/sessions\//)
  await expect(page.locator('.xterm')).toBeVisible()
  const second = idIn(page.url())
  expect(second).not.toBe(first)

  if (!isMobile) {
    // The keys of the terminal are the dialog's while one is open over it.
    await page.getByRole('button', { name: 'New session' }).click()
    const name = page.getByRole('dialog').getByLabel('Name')
    await name.press('Control+f')
    await name.press('Control+Shift+Enter')
    await expect(name).toBeFocused()
    expect(await page.evaluate(() => document.fullscreenElement)).toBeNull()
  }
  for (const id of [first, second]) await kill(id)
})

test('Changes opens a shell in the session folder', async ({ page }) => {
  const talk = await start('claude')
  const { baseURL, work } = loadState()
  await page.goto(`${baseURL}/sessions/${talk.id}`)
  await page.getByRole('button', { name: /^Changes/ }).click()
  const folder = page.getByRole('region', { name: 'Folder', exact: true })
  await folder.getByRole('button', { name: 'Open a shell in this folder' }).click()
  await expect(page).toHaveURL((url) => url.pathname.startsWith('/sessions/') && !url.pathname.endsWith(talk.id))
  const id = idIn(page.url())
  const { session } = await daemonApi().get<{ session: { harness: string; cwd: string } }>(`/sessions/${id}`)
  expect(session).toMatchObject({ harness: 'shell', cwd: work })
  await kill(id)
  await kill(talk.id)
})

test('the sidebar controls fit at each desktop width and the row menu can open', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone has its dock at the bottom')
  const session = await launch('shell', 'narrow')
  await authenticate(page)
  const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
  const row = sidebar.locator(`a[data-item="${session.id}"]`)
  await row.click()
  await showTerminal(page)
  for (const width of [768, 800, 970, 1024, 1279, 1280]) {
    await page.setViewportSize({ width, height: 800 })
    const expanded = width >= 1024
    await expect(sidebar.getByRole('button', { name: expanded ? 'Collapse the sidebar' : 'Open the sidebar' })).toBeVisible()
    await expect(sidebar.getByRole('button', { name: 'Search or start anything' })).toBeVisible()
    // The row menu deliberately overlays its link's trailing time, which hides when the menu button shows.
    const boxes = await sidebar.locator('a, button:not([data-row-menu])').evaluateAll((all) =>
      all.flatMap((el) => {
        const rect = el.getBoundingClientRect()
        const style = getComputedStyle(el)
        if (rect.width <= 1 || style.visibility !== 'visible' || Number(style.opacity) === 0) return []
        return [{ name: el.getAttribute('aria-label') ?? el.textContent, ...rect.toJSON() }]
      }))
    for (const [i, a] of boxes.entries()) {
      expect(a.left, `${a.name} at ${width}`).toBeGreaterThanOrEqual(0)
      expect(a.right, `${a.name} at ${width}`).toBeLessThanOrEqual(width)
      for (const b of boxes.slice(i + 1)) {
        const apart = a.right <= b.left + 0.5 || b.right <= a.left + 0.5 || a.bottom <= b.top || b.bottom <= a.top
        expect(apart, `${a.name} and ${b.name} at ${width}`).toBe(true)
      }
    }

    if (expanded) {
      await row.hover()
      const actions = sidebar.getByRole('button', { name: 'Actions for narrow' })
      await expect(actions).toHaveCSS('opacity', '1')
      await expect(actions).toBeInViewport({ ratio: 1 })
      await actions.click()
      await expect(page.getByRole('menuitem', { name: 'Attach', exact: true })).toBeVisible()
      await page.keyboard.press('Escape')
    }
  }
  await kill(session.id)
})
