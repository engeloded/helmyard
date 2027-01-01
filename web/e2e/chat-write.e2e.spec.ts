import { expect, test } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { DEVICES, PIXEL, capturePane, chatOfEachTest, claudeTalk, codexTalk, launch, log, now, photo, typeIn, viewers } from './chat-talk'
import { loadState, tmux } from './helpers'

// The whole way of a message: from the box in Chat, into the agent's own input box, into its
// transcript, and from there back into Chat. The agent draws a box as the real ones do.

for (const [device, options] of DEVICES) {
  test.describe(`writing on a ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('a sent skill confirmation disappears on its own', async ({ page }) => {
      const session = await launch('claude')
      typeIn(session.tmux_session, 'box')
      await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
      await page.route(`**/api/sessions/${session.id}/chat/messages`, (route) => {
        const { id } = route.request().postDataJSON() as { id: string }
        return route.fulfill({ json: { id, outcome: 'delivered' } })
      })
      await open(page, session)
      await page.getByRole('textbox', { name: 'Message' }).fill('/office-hours')
      await page.getByRole('button', { name: 'Send', exact: true }).click()
      const confirmation = page.getByText('/office-hours was sent.', { exact: true })
      await expect(confirmation).toBeVisible()
      await expect(confirmation).toHaveCount(0)
    })

    test('the warning about a message goes away when the agent writes it down late', async ({ page }) => {
      const talk = await claudeTalk()
      talk.agent('Ready.')
      const chat = `**/api/sessions/${talk.id}/chat/messages`
      let arrived = false
      await page.route(chat, (route) => {
        const { id } = route.request().postDataJSON() as { id: string }
        return route.fulfill({ json: { id, outcome: 'unconfirmed' } })
      })
      // The daemon's answer once it has seen the message in the conversation.
      await page.route(`${chat}/*`, (route) => route.fulfill({ json: { id: path.basename(route.request().url()), outcome: arrived ? 'delivered' : 'unconfirmed' } }))
      await open(page, { id: talk.id })
      await page.getByRole('textbox', { name: 'Message' }).fill('look at this')
      await page.locator('input[type=file]').setInputFiles(photo)
      await expect(page.getByAltText('Photo to send')).toBeVisible()
      await page.getByRole('button', { name: 'Send', exact: true }).click()
      const warning = page.getByText('This message may not have arrived')
      await expect(warning).toBeVisible()

      arrived = true
      talk.user('look at this')
      await expect(warning).toHaveCount(0)
    })

    for (const agent of ['claude', 'codex'] as const) {
      test(`${agent} shows a new attachment error and returns the draft`, async ({ page }) => {
        const session = await launch(agent)
        typeIn(session.tmux_session, 'box reject-photo')
        await expect.poll(() => capturePane(session.tmux_session)).toContain('? for shortcuts')
        await open(page, session)

        const box = page.getByRole('textbox', { name: 'Message' })
        const text = '  look at this\n  please  '
        const send = page.getByRole('button', { name: 'Send', exact: true })
        await box.fill(text)
        await page.locator('input[type=file]').setInputFiles(photo)
        await expect(page.getByAltText('Photo to send')).toBeVisible()
        await send.click()

        await expect(page.getByRole('status').filter({ hasText: 'Could not accept the attachment. Your message was not sent.' })).toBeVisible()
        await expect(box).toHaveValue(text)
        await expect(page.getByAltText('Photo to send')).toBeVisible()
        await expect(log(page).getByText('look at this')).toHaveCount(0)

        await send.click()
        await expect(log(page).getByText('look at this')).toHaveCount(1)
        await expect(box).toHaveValue('')
      })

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

    test('a pasted Codex photo has a thumbnail that opens in Chat', async ({ page }) => {
      const talk = await codexTalk()
      const imagePath = '/tmp/codex-clipboard-sessionbay.png'
      const turn = 'photo-turn'
      const harness = { provenance: { type: 'harness', hook: false } }
      const records = [
        {
          type: 'response_item',
          payload: {
            type: 'message', role: 'user', id: 'provider-item',
            content: [
              { type: 'input_text', text: `<image name=[Image #1] path="${imagePath}">` },
              { type: 'input_image', image_url: `data:image/png;base64,${PIXEL}` },
              { type: 'input_text', text: '</image>' },
              { type: 'input_text', text: 'Look at the photo' },
            ],
            internal_chat_message_metadata_passthrough: {
              turn_id: turn,
              content_item_kinds: ['images.wrapper', 'user.image', 'images.wrapper', 'user.text'],
              content_item_metadata: [harness, { provenance: { type: 'user' } }, harness, { provenance: { type: 'user' } }],
            },
          },
        },
        {
          type: 'event_msg',
          payload: {
            type: 'item_completed', turn_id: turn,
            item: { type: 'UserMessage', id: 'visible-item', content: [{ type: 'local_image', path: imagePath }, { type: 'text', text: 'Look at the photo' }] },
          },
        },
      ]
      talk.raw(records.map((record) => JSON.stringify({ timestamp: now(), ...record })).join('\n') + '\n')

      await open(page, talk)
      const conversation = log(page)
      const message = conversation.locator('[data-user-text]').filter({ hasText: 'Look at the photo' })
      await expect(message).toHaveCount(1)
      const thumbnail = conversation.getByRole('link', { name: 'Open the photo' })
      await expect(thumbnail.locator('img')).toBeVisible()
      await expect(message).toHaveText('Look at the photo')
      await expect.poll(() => thumbnail.locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(1)
      await thumbnail.click()
      await expect(page.getByRole('dialog', { name: 'Photo', exact: true }).locator('img')).toBeVisible()
    })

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
      // The terminal of a phone has a box of its own, which here writes to the shell.
      await expect(page.getByPlaceholder('Message the agent')).toHaveCount(0)
      if (device === 'phone') await expect(page.getByPlaceholder('Type a command')).toBeVisible()
      else await expect(page.getByRole('textbox', { name: 'Message' })).toHaveCount(0)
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
