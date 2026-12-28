import { expect, test } from '@playwright/test'
import { DEVICES, capturePane, chatButton, chatOfEachTest, claudeTalk, log } from './chat-talk'

// What Chat cannot make sense of stays in its place, and Terminal is always one tap away.

for (const [device, options] of DEVICES) {
  test.describe(`chat that cannot be shown on a ${device}`, () => {
    // A request of the service worker would pass the test by.
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('an unknown part of the conversation leads to the terminal', async ({ page }, info) => {
      const talk = await claudeTalk()
      talk.user('Please fix the bikes')
      talk.line('assistant', [{ type: 'from_a_newer_version' }])
      talk.agent('Done.')
      await open(page, talk)
      await expect(log(page).getByText('Something here cannot be shown. See Terminal.')).toBeVisible()
      await expect(log(page).getByText('Done.')).toBeVisible()
      await page.screenshot({ path: info.outputPath(`unknown-row-${device}.png`) })
      await log(page).getByRole('button', { name: 'Open Terminal' }).click()
      await expect(page.locator('.xterm-screen')).toBeVisible()
    })

    for (const [what, spoil, row] of [
      ['one row', { entries: [{ id: '1.0', kind: 'user', text: { from: 'elsewhere' } }] }, true],
      ['all of Chat', { queued: { from: 'elsewhere' }, turn: 'running' }, false],
    ] as const) {
      test(`an answer that makes ${what} fail leaves the terminal in reach`, async ({ page }, info) => {
        const talk = await claudeTalk()
        talk.user('Please fix the bikes')
        await page.route(/\/chat(\?|$)/, async (route) => {
          const answer = await route.fetch()
          await route.fulfill({ response: answer, json: { ...(await answer.json()), ...spoil } })
        })
        await open(page, talk)
        await expect(page.getByText(row ? 'Something here cannot be shown. See Terminal.' : 'Chat cannot show this conversation')).toBeVisible()
        await expect(chatButton(page)).toBeVisible()
        await page.screenshot({ path: info.outputPath(`${row ? 'bad-row' : 'bad-chat'}-${device}.png`) })
        await page.getByRole('button', { name: 'Open Terminal' }).click()
        await expect(page.locator('.xterm-screen')).toBeVisible()
        await page.locator('.xterm-screen').click()
        await page.keyboard.type('still here')
        await expect.poll(() => capturePane(talk.tmux)).toContain('still here')
      })
    }
  })
}
