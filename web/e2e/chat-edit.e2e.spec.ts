import { expect, test, type Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { DEVICES, capturePane, claudeTalk, codexTalk, log, sessionURL, setTheme, typeIn, type Talk } from './chat-talk'
import { kill, loadState } from './helpers'
import { STORAGE_ENV } from './state'

// An earlier message is changed: the agent forgets it and what came after it, and gets the new one.

/** Goes back to the second of two messages with the same words, and sends other ones. */
async function editsAMessage(page: Page, talk: Talk, agent: 'Claude' | 'Codex', touch: boolean) {
  const asked = path.join(loadState().home, `rewind-${randomUUID()}.json`)
  const messages = ['Look at the bookings', 'go on', 'Write a test', 'go on', 'Run `make test`, then fix <i>all</i> of it', ...(agent === 'Claude' ? ['! echo hi'] : []), 'Now the docs']
  fs.writeFileSync(asked, JSON.stringify({ file: talk.file, codex: agent === 'Codex', messages }))
  typeIn(talk.tmux, `rewind ${asked}`)
  await page.goto(`${sessionURL(talk.id)}?view=chat`)
  await expect(log(page).getByText('Answer to Now the docs')).toBeInViewport()

  const box = page.getByRole('textbox', { name: 'Message' })
  const press = async (name: string, within: Pick<Page, 'getByRole'> = page) => {
    const button = within.getByRole('button', { name, exact: true })
    if (touch) await button.tap()
    else await button.click()
  }
  const shoot = async (name: string) => {
    for (const theme of ['light', 'dark'] as const) {
      await setTheme(page, theme)
      await page.waitForTimeout(500) // the colours fade
      await page.screenshot({ path: test.info().outputPath(`${touch ? 'phone' : 'desktop'}-${theme}-${name}-${agent}.png`) })
    }
  }
  const row = log(page).locator('[data-row]').filter({ hasText: 'go on' }).filter({ has: page.locator('[data-user-message]') }).nth(1)

  await box.fill('A draft of mine')
  if (!touch) await row.hover()
  await shoot('edit-button')
  await press('Edit your message', row)
  await expect(box).toHaveValue('go on')
  await expect(box).toBeFocused()
  const viewport = page.viewportSize()!
  try {
    await page.setViewportSize({ width: 750, height: 170 })
    const cancel = page.getByRole('button', { name: 'Cancel', exact: true })
    await expect(cancel).toBeInViewport({ ratio: 1 })
    await expect(page.getByRole('button', { name: 'Send', exact: true })).toBeInViewport({ ratio: 1 })
    const text = (await box.boundingBox())!
    expect((await cancel.boundingBox())!.y).toBeGreaterThanOrEqual(text.y + text.height - 1)
    await press('Cancel')
  } finally {
    await page.setViewportSize(viewport)
  }
  await expect(box).toHaveValue('A draft of mine')

  if (!touch) await row.hover()
  await press('Edit your message', row)
  await box.fill('go on, but slowly')
  await shoot('editing')
  await press('Send')
  const question = page.getByRole('dialog')
  await expect(question).toContainText(/your .*later message/)
  await shoot('question')
  expect(capturePane(talk.tmux)).toContain('Now the docs')
  await press('Go back and send', question)

  await expect(log(page).getByText('Answer to go on, but slowly')).toBeInViewport({ timeout: 30_000 })
  await expect(box).toHaveValue('A draft of mine')
  await expect(log(page).getByText('Now the docs', { exact: true })).toHaveCount(0)
  await expect(log(page).getByText('go on', { exact: true })).toHaveCount(1)
  await expect(log(page).getByText('Write a test', { exact: true })).toHaveCount(1)
  await shoot('went-back')
}

for (const engine of ['webkit', 'chromium'] as const) {
  for (const [agent, start] of [['Claude', claudeTalk], ['Codex', codexTalk]] as const) {
    for (const [device, options] of DEVICES) {
      test(`${agent}: an earlier message is edited on a ${device} in ${engine}`, async ({ playwright }) => {
        test.setTimeout(120_000)
        const talk: Talk = await start()
        const browser = await playwright[engine].launch()
        try {
          const context = await browser.newContext({ ...options, serviceWorkers: 'block', storageState: process.env[STORAGE_ENV], permissions: engine === 'chromium' ? ['clipboard-read', 'clipboard-write'] : [] })
          context.setDefaultTimeout(15_000)
          const page = await context.newPage()
          await editsAMessage(page, talk, agent, device === 'phone')
        } finally {
          await browser.close()
          await kill(talk.id)
        }
      })
    }
  }
}
