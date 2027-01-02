import * as fs from 'node:fs'
import * as path from 'node:path'
import { randomUUID } from 'node:crypto'
import { test, expect, type Page } from '@playwright/test'
import { authenticate, daemonApi, kill, loadState } from './helpers'

// Conversations that the app never started are found, searched and resumed in their own folder.

/** Writes a conversation as the agent would, in the run's own home. */
function talk(agent: 'claude' | 'codex', text: string, cwd = loadState().work): string {
  const { home } = loadState()
  const id = randomUUID()
  const file =
    agent === 'claude'
      ? path.join(home, '.claude/projects', cwd.replace(/[^A-Za-z0-9]/g, '-'), `${id}.jsonl`)
      : path.join(home, '.codex/sessions/2026/01/02', `rollout-2026-01-02T03-04-05-${id}.jsonl`)
  const lines =
    agent === 'claude'
      ? [{ type: 'user', cwd, gitBranch: 'topic', message: { role: 'user', content: text } }]
      : [
          { type: 'session_meta', payload: { id, cwd, originator: 'codex-tui', source: 'cli', thread_source: 'user', git: { branch: 'topic' } } },
          { type: 'event_msg', payload: { type: 'item_completed', item: { type: 'UserMessage', content: [{ type: 'text', text }] } } },
        ]
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, lines.map((line) => JSON.stringify(line) + '\n').join(''))
  return id
}

async function openPicker(page: Page) {
  await page.getByRole('button', { name: 'Resume a conversation' }).click()
  const dialog = page.getByRole('dialog', { name: 'Resume a conversation' })
  await expect(dialog.getByRole('button', { name: 'Claude', exact: true })).toBeVisible()
  return dialog
}

for (const agent of ['claude', 'codex'] as const) {
  test(`@small a ${agent} conversation from outside is found and resumed`, async ({ page }) => {
    const word = randomUUID().slice(0, 8) // the desktop's and the phone's run share the home
    const id = talk(agent, `mend the fence ${word}`)
    talk(agent, 'something else')
    await authenticate(page)
    const dialog = await openPicker(page)
    await dialog.getByRole('button', { name: agent === 'claude' ? 'Claude' : 'Codex', exact: true }).click()
    await dialog.getByLabel('Agent').selectOption(agent)
    // The listing of the folders stands for a moment.
    await expect(async () => {
      await dialog.getByRole('searchbox').fill('')
      await dialog.getByRole('searchbox').fill(`fence ${word}`)
      await expect(dialog.getByRole('listitem')).toHaveCount(1, { timeout: 2000 })
    }).toPass({ timeout: 20_000 })
    const row = dialog.locator(`[data-conversation="${id}"]`)
    await expect(row).toContainText('topic')
    const box = (await dialog.boundingBox())!
    expect(box.x).toBeGreaterThanOrEqual(0)
    expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
    await row.getByRole('button').click()
    await expect(page).toHaveURL(/\/sessions\/[^/]+$/)
    const session = new URL(page.url()).pathname.split('/').pop()!
    const read = (await daemonApi().get<{ session: object }>(`/sessions/${session}`)).session
    expect(read).toMatchObject({ agent, session_id: id, cwd: loadState().work, permission_mode: 'ask' })
    await kill(session)
  })
}

test('the New dialog and the palette lead there too', async ({ page }) => {
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).click()
  await page.getByRole('button', { name: 'Resume a past conversation instead' }).click()
  const dialog = page.getByRole('dialog', { name: 'Resume a conversation' })
  await expect(dialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await page.getByRole('button', { name: 'Search or start anything' }).first().click()
  await page.getByRole('combobox').fill('resume a')
  await page.keyboard.press('Enter')
  await expect(dialog).toBeVisible()
})

const shot = (page: Page, name: string) => (process.env.SESSIONBAY_SHOTS ? page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/${name}-${test.info().project.name}.png` }) : undefined)

test('a model is chosen for a new session, and another for going on with it', async ({ page }) => {
  test.slow()
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).click()
  const dialog = page.getByRole('dialog', { name: 'New session' })
  await dialog.getByLabel('Agent').selectOption('claude')
  const model = dialog.getByLabel('Model', { exact: true })
  await expect(model.locator('option').first()).toHaveText(/^The agent’s own/)
  await model.selectOption({ label: 'Another model…' })
  await dialog.getByLabel('Model, full name').fill('model-one')
  // One agent is asked at a time, and the default one of this run never answers.
  await expect(dialog.getByLabel('Effort')).toBeVisible({ timeout: 40_000 })
  await dialog.getByLabel('Effort').selectOption('high')
  await shot(page, 'launch-model')
  expect(await dialog.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await dialog.getByLabel('Agent').selectOption('codex')
  await expect(model).toHaveValue('')
  await dialog.getByLabel('Agent').selectOption('claude')
  await model.selectOption({ label: 'Another model…' })
  await dialog.getByLabel('Model, full name').fill('model-one')
  await dialog.getByLabel('Effort').selectOption('high')
  await dialog.getByRole('button', { name: 'Launch' }).click()
  await expect(page).toHaveURL(/\/sessions\/[^/]+$/)
  const id = new URL(page.url()).pathname.split('/').pop()!
  const read = async () => (await daemonApi().get<{ session: { model: string; effort?: string; session_id: string; cwd: string } }>(`/sessions/${id}`)).session
  const first = await read()
  expect(first).toMatchObject({ model: 'model-one', effort: 'high' })
  await kill(id)

  const word = randomUUID().slice(0, 8)
  const file = path.join(loadState().home, '.claude/projects', first.cwd.replace(/[^A-Za-z0-9]/g, '-'), `${first.session_id}.jsonl`)
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, fs.readFileSync(path.join(path.dirname(file), `${talk('claude', `paint the gate ${word}`, first.cwd)}.jsonl`), 'utf8').replace(/"sessionId":"[^"]+"/g, `"sessionId":"${first.session_id}"`))
  await page.goto(loadState().baseURL)
  const picker = await openPicker(page)
  await picker.getByRole('button', { name: 'Claude', exact: true }).click()
  await picker.getByLabel('Agent').selectOption('claude')
  await picker.getByLabel('Model', { exact: true }).selectOption({ label: 'Another model…' })
  await picker.getByLabel('Model, full name').fill('model-two')
  await expect(picker.getByLabel('Effort')).toBeVisible({ timeout: 40_000 })
  await picker.getByLabel('Effort').selectOption('low')
  const row = picker.locator(`[data-conversation="${first.session_id}"]`)
  await expect(async () => {
    await picker.getByRole('searchbox').fill('')
    await picker.getByRole('searchbox').fill(`gate ${word}`)
    await expect(row).toBeVisible({ timeout: 2000 })
  }).toPass({ timeout: 20_000 })
  await shot(page, 'resume-model')
  expect(await picker.evaluate((el) => el.scrollWidth <= el.clientWidth)).toBe(true)
  await row.getByRole('button').click()
  await expect(page).toHaveURL(new RegExp(`/sessions/${id}$`))
  expect(await read()).toMatchObject({ model: 'model-two', effort: 'low' })
  await kill(id)
})
