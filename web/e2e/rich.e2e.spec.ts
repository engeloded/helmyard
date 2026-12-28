import { execFileSync } from 'node:child_process'
import { mkdtempSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { test, expect } from '@playwright/test'
import { authenticate, daemonApi, inTerminal, kill, launch, loadState, showTerminal } from './helpers'

// What is around the sessions, against the real daemon: the way back into one that ended, the
// history with its search, the command palette, and the panel beside a session.

const openPalette = 'Search or start anything'

test('an ended session is on the home page, is found in the history, and is resumed with a click', async ({ page }) => {
  const label = `rounding ${Date.now()}`
  const session = await launch('claude', label)
  const state = async () => (await daemonApi().get<{ session: { state: string; session_id: string } }>(`/sessions/${session.id}`)).session
  await expect.poll(async () => (await state()).session_id).not.toBe('')
  await kill(session.id)
  const { baseURL } = await authenticate(page)
  await expect(page.getByRole('region', { name: 'Recent work' }).locator(`[data-session="${session.id}"]`)).toContainText('Stopped')
  await expect(page.getByRole('region', { name: 'Activity' })).toContainText(`${label} was stopped`)

  // The old address of a search still works.
  await page.goto(`${baseURL}/?q=${encodeURIComponent(label.slice(3))}`)
  await expect(page).toHaveURL(/\/history\?q=/)
  const row = page.locator(`[data-session="${session.id}"]`)
  await expect(row.locator('mark').first()).toHaveText(label.slice(3))
  await expect(page.getByRole('main').locator('[data-session]')).toHaveCount(1)
  await row.getByRole('button', { name: 'Resume' }).click()
  await expect(page).toHaveURL(`${baseURL}/sessions/${session.id}`)
  await expect.poll(async () => (await state()).state, { timeout: 20_000 }).toBe('running')
  await kill(session.id)
})

test('the command palette goes to a session, and leaves Ctrl+K to the terminal', async ({ page, isMobile }) => {
  test.skip(isMobile, 'a phone has no such keys')
  const session = await launch('shell', 'the one to find')
  await authenticate(page)
  await page.keyboard.press('Control+k')
  const input = page.getByRole('combobox', { name: openPalette })
  await expect(input).toBeFocused()
  await input.fill('one to f')
  await expect(page.getByRole('option', { selected: true })).toContainText('the one to find')
  await page.keyboard.press('Enter')
  await expect(page).toHaveURL(new RegExp(`/sessions/${session.id}$`))
  await showTerminal(page)
  await page.locator('.xterm').click()
  await page.keyboard.press('Control+k')
  await page.waitForTimeout(300)
  await expect(input).toHaveCount(0)
  await page.keyboard.press('Control+Shift+K')
  await expect(input).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(input).toHaveCount(0)
  await kill(session.id)
})

test('the panel of a session shows what changed in its folder, and how', async ({ page, isMobile }) => {
  const folder = mkdtempSync(join(loadState().work, 'repo-'))
  const git = (...args: string[]) => execFileSync('git', ['-c', 'user.name=t', '-c', 'user.email=t@example.com', ...args], {
    cwd: folder,
    env: { PATH: process.env.PATH, HOME: folder }, // no GIT_DIR of a hook that runs the tests
  })
  git('init', '-q', '-b', 'trunk')
  writeFileSync(join(folder, 'total.txt'), 'one\ntwo\n')
  git('add', '.')
  git('commit', '-qm', 'Begin')
  writeFileSync(join(folder, 'total.txt'), 'one\nthree\n')
  const { session } = await daemonApi().post<{ session: { id: string } }>('/sessions', { shell: true, cwd: folder, label: 'with changes' })

  const { baseURL } = await authenticate(page)
  await inTerminal(page, session)
  await page.goto(`${baseURL}/sessions/${session.id}`)
  await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
  const panel = isMobile ? page.getByRole('dialog', { name: 'Files and timeline' }) : page.getByRole('complementary', { name: 'Files and timeline' })
  await expect(panel).toHaveCount(0) // it opens only when asked for
  if (isMobile) await page.getByRole('button', { name: 'Session actions' }).click()
  await page.getByRole('button', { name: 'Files and timeline' }).click()
  await expect(panel).toContainText('trunk')
  await expect(panel).toContainText('1 changed file')
  await expect(panel.getByRole('region', { name: 'Timeline' })).toContainText('Started')
  await panel.getByRole('button', { name: /total\.txt/ }).click()
  const diff = page.getByRole('dialog', { name: 'total.txt' })
  await expect(diff).toContainText('three')
  await expect(diff).toContainText('two')
  await page.keyboard.press('Escape')
  await expect(diff).toHaveCount(0)

  if (!isMobile) {
    // Closed, it stays closed over a reload.
    await page.getByRole('button', { name: 'Files and timeline' }).click()
    await expect(panel).toHaveCount(0)
    await page.reload()
    await expect(page.locator('.xterm')).toBeVisible({ timeout: 15_000 })
    await expect(panel).toHaveCount(0)
  }
  await kill(session.id)
})
