import { test, expect } from '@playwright/test'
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

test('the parts of the header do not overlap between a phone and a desktop', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone has its dock at the bottom')
  const session = await launch('shell', 'narrow')
  await authenticate(page)
  await page.locator(`[data-sidebar] a[data-item="${session.id}"]`).click()
  await showTerminal(page)
  for (const width of [768, 800, 970, 1024, 1279, 1280]) {
    await page.setViewportSize({ width, height: 800 })
    const header = page.getByRole('complementary', { name: 'Sidebar' })
    await expect(header.getByRole('button', { name: 'Search or start anything' })).toBeVisible()
    const boxes = await header.locator('a, button').evaluateAll((all) =>
      all.map((el) => ({ name: el.getAttribute('aria-label') ?? el.textContent, ...el.getBoundingClientRect().toJSON() })).filter((b) => b.width > 1))
    for (const [i, a] of boxes.entries()) {
      expect(a.left, `${a.name} at ${width}`).toBeGreaterThanOrEqual(0)
      expect(a.right, `${a.name} at ${width}`).toBeLessThanOrEqual(width)
      for (const b of boxes.slice(i + 1)) {
        const apart = a.right <= b.left + 0.5 || b.right <= a.left + 0.5 || a.bottom <= b.top || b.bottom <= a.top
        expect(apart, `${a.name} and ${b.name} at ${width}`).toBe(true)
      }
    }

  }
  await kill(session.id)
})
