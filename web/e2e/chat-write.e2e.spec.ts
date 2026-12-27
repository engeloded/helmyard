import { expect, test } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { DEVICES, capturePane, chatOfEachTest, launch, log, photo, typeIn, viewers } from './chat-talk'
import { loadState, tmux } from './helpers'

// The whole way of a message: from the box in Chat, into the agent's own input box, into its
// transcript, and from there back into Chat. The agent draws a box as the real ones do.

for (const [device, options] of DEVICES) {
  test.describe(`writing on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    for (const agent of ['claude', 'codex'] as const) {
      test(`${agent} gets what is written in Chat, also after /clear`, async ({ page }) => {
        const session = await launch(agent)
        typeIn(session.tmux_session, 'box')
        await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
        await open(page, session)
        const box = page.getByRole('textbox', { name: 'Message' })
        const send = async (text: string) => {
          await box.fill(text)
          await page.getByRole('button', { name: 'Send', exact: true }).click()
          await expect(box).toHaveValue('')
        }

        await send('first words\nof two lines')
        await expect(log(page).getByText('first words')).toHaveCount(1, { timeout: 20_000 })
        await expect(log(page).getByText('You wrote 24 characters and 0 photos')).toBeVisible()

        await page.locator('input[type=file]').setInputFiles(photo)
        await expect(page.getByAltText('Photo to send')).toBeVisible()
        await send('look at this')
        await expect(log(page).getByText('You wrote 12 characters and 1 photos')).toBeVisible({ timeout: 20_000 })

        await send('/clear')
        await expect.poll(() => tmux('capture-pane', '-p', '-t', session.tmux_session)).not.toContain('/clear')
        await send('and a new start')
        await expect(log(page).getByText('You wrote 15 characters and 0 photos')).toBeVisible({ timeout: 20_000 })
        await expect(log(page).getByText('first words')).toHaveCount(0)
        await expect(log(page).getByText('and a new start')).toHaveCount(1)

        // Nobody looked at the terminal for it, and the daemon's log tells nothing of it.
        expect(viewers(session.tmux_session)).toBe('')
        expect(fs.readFileSync(path.join(loadState().root, 'daemon.log'), 'utf8')).not.toMatch(/first words|look at this|a new start|You wrote/)
      })
    }

    test('the time beside a message breaks none of its words', async ({ page }) => {
      const session = await launch('claude')
      typeIn(session.tmux_session, 'box')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
      await open(page, session)
      const box = page.getByRole('textbox', { name: 'Message' })
      const word = 'internationalisation-of-everything'
      for (const [i, text] of ['Short', word].entries()) {
        await box.fill(text)
        await page.getByRole('button', { name: 'Send', exact: true }).click()
        const said = log(page).locator('[data-user-text]').nth(i)
        await expect(said).toHaveText(text, { timeout: 20_000 })
        const { height } = (await said.boundingBox())!
        expect(height).toBeLessThan(40) // one line
      }
    })

    test('an agent that ended takes no message in Chat, and says how to see why', async ({ page }) => {
      const session = await launch('claude')
      await open(page, session)
      tmux('send-keys', '-t', session.tmux_session, 'C-d')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('This shell stays')
      await expect(page.getByText(/^The agent (has ended|ended with status)/)).toBeVisible({ timeout: 30_000 })
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
      await page.getByRole('button', { name: 'Open Terminal' }).click()
      await expect(page).toHaveURL(new RegExp(session.id))
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
    })

    test('an agent that is started again in the shell it left goes on in Chat', async ({ page }) => {
      const session = await launch('claude')
      tmux('send-keys', '-t', session.tmux_session, 'C-d')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('This shell stays')
      typeIn(session.tmux_session, `clear; python3 '${path.join(path.dirname(fileURLToPath(import.meta.url)), 'fake-talk.py')}' claude`)
      await expect.poll(() => capturePane(session.tmux_session).split('talk-ready').length).toBe(2)
      typeIn(session.tmux_session, 'box')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
      await open(page, session)
      const box = page.getByRole('textbox', { name: 'Message' })
      await box.fill('once more')
      await page.getByRole('button', { name: 'Send', exact: true }).click()
      await expect(log(page).getByText('You wrote 9 characters and 0 photos')).toBeVisible({ timeout: 20_000 })
      await expect(page.getByText('agent ended')).toHaveCount(0)
    })
  })
}

// The rig's agent keeps no queue, so the daemon's answers about one are put in here.
for (const [device, options] of DEVICES) {
  test.describe(`the queue on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('what the agent keeps can be sent now or taken back', async ({ page }, info) => {
      const session = await launch('claude')
      typeIn(session.tmux_session, 'box')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
      let queued = [{ text: 'and the tests' }]
      const actions: string[] = []
      await page.route(/\/chat\?(.*&)?queue=1$/, async (route) => {
        const response = await route.fetch()
        if (!response.ok()) return route.fulfill({ response })
        await route.fulfill({ response, json: { ...(await response.json()), turn: 'running', queued } })
      })
      await page.route(/\/chat\/queue$/, async (route) => {
        const { action } = route.request().postDataJSON() as { action: string }
        actions.push(action)
        const returned = action === 'back' ? queued.map((m) => ({ ...m, photos: [] })) : []
        queued = []
        await route.fulfill({ json: { outcome: 'done', returned } })
      })
      await open(page, session)
      await page.getByRole('textbox', { name: 'Message' }).fill('hello')
      await page.getByRole('button', { name: 'Send', exact: true }).click()
      const queue = page.getByRole('region', { name: 'Queued messages' })
      await expect(queue.getByText('and the tests')).toBeVisible({ timeout: 20_000 })
      await page.screenshot({ path: info.outputPath('queue.png') })
      await queue.getByRole('button', { name: 'Send now' }).click()
      await expect(queue).toHaveCount(0)
      queued = [{ text: 'and the docs' }]
      await queue.getByRole('button', { name: 'Take back' }).click()
      await expect(queue).toHaveCount(0)
      await expect(page.getByRole('textbox', { name: 'Message' })).toHaveValue(/and the docs/)
      expect(actions).toEqual(['send', 'back'])
      await page.unrouteAll({ behavior: 'ignoreErrors' })
    })
  })
}
