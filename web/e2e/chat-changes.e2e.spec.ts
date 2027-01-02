import { expect, test, type Page } from '@playwright/test'
import { execFileSync } from 'node:child_process'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, claudeTalk, codexTalk, log, now, sessionURL, setTheme, smallTargets, type Talk } from './chat-talk'
import { kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'
import { inPane, panes, tabs } from './tabs'

// What git tells of the folders that a session works in, from the button above its conversation.

/** A repository with a branch, on which one file is committed and three are not. */
function shopWithChanges(): string {
  const { home, env } = loadState()
  const repo = path.join(home, `shop-${randomUUID().slice(0, 8)}`)
  const put = (name: string, text: string) => {
    fs.mkdirSync(path.dirname(path.join(repo, name)), { recursive: true })
    fs.writeFileSync(path.join(repo, name), text)
  }
  // No GIT_DIR of a hook that runs the tests.
  const git = (...args: string[]) => execFileSync('git', ['-C', repo, '-c', 'user.name=e2e', '-c', 'user.email=e2e@example.invalid', '-c', 'commit.gpgsign=false', ...args], { env: { PATH: env.PATH, HOME: home } })
  put('store/bookings.go', 'package store\n\nfunc Book() error {\n\treturn nil\n}\n')
  git('init', '-q', '-b', 'main')
  git('add', '.')
  git('commit', '-qm', 'first')
  git('checkout', '-qb', 'fix')
  put('store/committed.go', 'package store\n')
  git('add', '.')
  git('commit', '-qm', 'second')
  put('store/bookings.go', `package store\n\nfunc Book() error {\n\treturn ErrTaken // ${'long '.repeat(40)}\n}\n`)
  put('store/014.sql', 'ALTER TABLE t ADD c int;\n')
  put('.env', 'NAME=not-for-the-page\n')
  return repo
}

/** What a script changed in another repository than the session's own, which no transcript tells. */
async function readsFolderChanges(page: Page, talk: Talk, agent: 'Claude' | 'Codex', touch: boolean) {
  const repo = shopWithChanges()
  const { work } = loadState()
  talk.user('Fix it in the shop.')
  const command = `cd ${repo} && python3 fix.py`
  if (agent === 'Claude') talk.raw(`${JSON.stringify({ type: 'assistant', uuid: randomUUID(), timestamp: now(), cwd: work, message: { role: 'assistant', content: [{ type: 'tool_use', id: 'toolu_1', name: 'Bash', input: { command } }] } })}\n`)
  else talk.raw(`${JSON.stringify({ timestamp: now(), type: 'event_msg', payload: { type: 'item_completed', item: { type: 'CommandExecution', id: 'c1', cwd: work, status: 'completed', command: ['bash', '-lc', command], parsed_cmd: [], aggregated_output: '', exit_code: 0 } } })}\n`)
  talk.agent('Fixed.')
  const press = (at: ReturnType<Page['locator']>) => (touch ? at.tap() : at.click())
  await page.goto(`${sessionURL(talk.id)}?view=chat`)
  await expect(log(page).getByText('Fixed.')).toBeVisible()
  const button = page.getByRole('button', { name: /^Git/ })
  if (touch) expect((await button.boundingBox())!.x).toBeLessThan(page.viewportSize()!.width - 60)
  const panel = page.getByRole(touch ? 'dialog' : 'complementary', { name: 'Files and timeline' })
  await expect(panel).toHaveCount(0)
  await expect(button).toHaveAccessibleName('Git, 3 not committed', { timeout: 15_000 })
  // On a phone the count is a badge: one above the button is cut off by the top of the screen.
  if (touch) expect((await button.locator('span').last().boundingBox())!.y).toBeGreaterThanOrEqual((await button.boundingBox())!.y)
  await press(button)

  // The session's own folder is no repository, so the one it worked in is shown.
  await expect(panel.getByRole('region', { name: '3 changed files' })).toBeVisible({ timeout: 15_000 })
  await expect(panel.getByText('fix', { exact: true })).toBeVisible()
  await expect(panel.getByText('may hold a secret, not shown')).toBeVisible()
  await expect(panel.getByRole('button', { name: /\.env/ })).toBeDisabled()
  if (touch) expect(await smallTargets(page)).toEqual([])
  for (const theme of ['light', 'dark'] as const) {
    await setTheme(page, theme)
    await page.waitForTimeout(500) // the colours fade
    await page.screenshot({ path: test.info().outputPath(`changes-${agent}-${touch ? 'phone' : 'desktop'}-${theme}.png`) })
  }
  await press(panel.getByRole('button', { name: 'Branch', exact: true }))
  await expect(panel.getByRole('region', { name: '4 changed files' })).toBeVisible()
  await expect(panel.getByText('Since fix left main, with what is not committed.')).toBeVisible()

  // A committed file has its diff only in this comparison.
  const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= innerWidth)
  await press(panel.getByRole('button', { name: /committed\.go/ }))
  if (touch) {
    const diff = page.getByRole('dialog', { name: 'committed.go' })
    await expect(diff.locator('[data-line]').first()).toContainText('package store')
    await expect(diff.getByText('of 3')).toBeVisible()
    expect(await fits()).toBe(true)
    await page.keyboard.press('Escape')
    await expect(diff).toHaveCount(0)
  } else {
    // Several are read beside the conversation, which stays in view.
    await press(panel.getByRole('button', { name: /bookings\.go/ }))
    await expect(panel.locator('[data-unfolded]')).toHaveCount(2)
    await expect(panel.getByLabel('Changes in store/committed.go')).toContainText('package store')
    await expect(panel.getByLabel('Changes in store/bookings.go')).toContainText('ErrTaken')
    expect((await panel.boundingBox())!.width).toBeGreaterThan(400)
    await expect(log(page).getByText('Fixed.')).toBeInViewport()
    expect(await fits()).toBe(true)
    await page.screenshot({ path: test.info().outputPath(`changes-${agent}-unfolded.png`) })
  }

  // What changed a moment ago is there at once.
  fs.writeFileSync(path.join(repo, 'later.txt'), 'later\n')
  await press(panel.getByRole('button', { name: 'Refresh the changes' }))
  await expect(panel.getByRole('region', { name: '5 changed files' })).toBeVisible({ timeout: 5000 })
  fs.rmSync(path.join(repo, 'later.txt'))
  await press(panel.getByRole('button', { name: 'Refresh the changes' }))
  await expect(panel.getByRole('region', { name: '4 changed files' })).toBeVisible({ timeout: 5000 })
  expect(await page.content()).not.toContain('not-for-the-page')

  // Chat goes on beside it, or is there again after it.
  if (touch) await press(panel.getByRole('button', { name: 'Close' }))
  else await press(button)
  await expect(panel).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Git, 3 not committed' })).toBeVisible()
  await expect(log(page).getByText('Fixed.')).toBeVisible()
}

for (const engine of ['webkit', 'chromium'] as const) {
  for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk]] as const) {
    for (const [device, options] of DEVICES) {
      test(`${agent}: the changes of a folder on a ${device} in ${engine}`, async ({ playwright }) => {
        const talk: Talk = await start()
        const browser = await playwright[engine].launch()
        try {
          // Leave room for multiple inline diffs beside Chat and the open sidebar.
          const viewport = device === 'desktop' ? { width: 1440, height: 900 } : options.viewport
          const context = await browser.newContext({ ...options, viewport, permissions: [], serviceWorkers: 'block', storageState: process.env[STORAGE_ENV] })
          await readsFolderChanges(await context.newPage(), talk, agent, device === 'phone')
        } finally {
          await browser.close()
          await kill(talk.id)
        }
      })
    }
  }
}

for (const [device, options] of DEVICES) {
  test(`session Git pull request on ${device}`, async ({ browser }) => {
    const talk = await claudeTalk()
    const context = await browser.newContext({ ...options, storageState: process.env[STORAGE_ENV] })
    const created = 'https://github.com/example/shop/pull/12'
    const manual = 'https://github.com/example/shop/pull/13'
    try {
      talk.user('Open a pull request.')
      talk.raw(JSON.stringify({ type: 'assistant', uuid: randomUUID(), timestamp: now(), message: { content: [{ type: 'tool_use', id: 'create', name: 'Bash', input: { command: 'gh pr create' } }] } }) + '\n')
      talk.raw(JSON.stringify({ type: 'user', uuid: randomUUID(), timestamp: now(), message: { content: [{ type: 'tool_result', tool_use_id: 'create', content: created }] } }) + '\n')
      talk.agent('Opened.')
      const page = await context.newPage()
      await page.goto(`${sessionURL(talk.id)}?view=chat`)
      await expect(log(page).getByText('Opened.')).toBeVisible()
      const git = page.getByRole('button', { name: /^Git/ })
      await git.click()
      const pull = page.getByRole('region', { name: 'Pull request' })
      const external = pull.getByRole('link', { name: 'Open on GitHub' })
      await expect(external).toHaveAttribute('href', created)
      await expect(external).toHaveAttribute('target', '_blank')
      await expect(pull.getByRole('link', { name: 'Open in SessionBay' })).toHaveAttribute('href', `/pulls?pr=${encodeURIComponent(created)}`)
      await pull.getByRole('button', { name: 'Replace PR' }).click()
      await pull.getByRole('textbox', { name: 'GitHub PR URL' }).fill(manual + '?tab=conversation#discussion')
      await pull.getByRole('button', { name: 'Save PR' }).click()
      await expect(external).toHaveAttribute('href', manual)
      await context.route('https://github.com/example/shop/pull/*', (route) => route.fulfill({ body: 'GitHub PR fixture' }))
      const [outside] = await Promise.all([page.waitForEvent('popup'), external.click()])
      await expect(outside.getByText('GitHub PR fixture')).toBeVisible()
      await outside.close()
      await pull.getByRole('button', { name: 'Remove PR' }).click()
      await expect(pull.getByRole('button', { name: 'Attach PR' })).toBeVisible()
      await page.reload()
      await expect(log(page).getByText('Opened.')).toBeVisible()
      if (!(await pull.isVisible())) await git.click()
      await expect(pull.getByRole('button', { name: 'Attach PR' })).toBeVisible()
      await expect(external).toHaveCount(0)
      await pull.getByRole('button', { name: 'Attach PR' }).click()
      await pull.getByRole('textbox', { name: 'GitHub PR URL' }).fill(created)
      await pull.getByRole('button', { name: 'Save PR' }).click()
      const destination = device === 'desktop' ? inPane(page, 'Pull requests') : page
      if (device === 'desktop') {
        await pull.getByRole('button', { name: 'Open pull request in' }).click()
        await page.getByRole('menuitem', { name: 'Split right' }).click()
        await expect(panes(page)).toHaveCount(2)
      } else {
        await pull.getByRole('link', { name: 'Open in SessionBay' }).click()
      }
      const detail = destination.getByRole('region', { name: 'Pull request details' })
      await expect(detail.getByRole('heading', { name: 'example/shop #12' })).toBeVisible()
      await expect(detail.getByRole('link', { name: 'Open on GitHub' })).toHaveAttribute('href', created)
      if (device === 'desktop') {
        const sessionPane = panes(page).first().frameLocator('iframe')
        const open = sessionPane.getByRole('button', { name: 'Open pull request in' })
        if (!(await open.isVisible())) await sessionPane.getByRole('button', { name: /^Git/ }).click()
        await open.click()
        await sessionPane.getByRole('menuitem', { name: 'Open in new tab' }).click()
        await expect(tabs(page)).toHaveCount(2)
        await expect(inPane(page, 'Pull requests').getByRole('heading', { name: 'example/shop #12' })).toBeVisible()
      }
    } finally {
      await context.close()
      await kill(talk.id)
    }
  })
}
