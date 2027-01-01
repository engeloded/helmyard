import { expect, test } from '@playwright/test'
import { readFileSync } from 'node:fs'
import { DEVICES, chatOfEachTest, codexTalk, log, now } from './chat-talk'

const capture = readFileSync(new URL('../../internal/chat/testdata/codex-agent-photos.jsonl', import.meta.url), 'utf8')
  .trim().split('\n').map((line) => JSON.parse(line) as { timestamp: string })

for (const [device, options] of DEVICES) {
  test.describe(`Codex agent photos on ${device}`, () => {
    test.use({ ...options, serviceWorkers: 'block' })
    const { open } = chatOfEachTest()

    test('recorded screenshots open inline, including after reload', async ({ page }) => {
      const talk = await codexTalk()
      talk.raw(capture.map((record) => JSON.stringify({ ...record, timestamp: now() })).join('\n') + '\n')
      talk.agent('![Desktop preview](/example/artifacts/desktop.png)\n\n[Phone preview](/example/artifacts/phone.png)\n\n![Other preview](https://example.test/other.png)')
      await page.route('https://example.test/**', route => route.abort())
      const remoteRequests: string[] = []
      page.on('request', (request) => {
        if (new URL(request.url()).hostname === 'example.test') remoteRequests.push(request.url())
      })

      await open(page, talk)
      const thumbnails = log(page).getByRole('link', { name: 'Open the photo' })
      const photo = page.getByRole('dialog', { name: 'Photo', exact: true })
      await expect(thumbnails).toHaveCount(2)
      await page.reload()
      await expect(thumbnails).toHaveCount(2)
      for (const [index, width] of [4, 2].entries()) {
        const thumbnail = thumbnails.nth(index)
        await expect.poll(() => thumbnail.locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(width)
        await thumbnail.click()
        await expect(photo.locator('img')).toBeVisible()
        await expect.poll(() => photo.locator('img').evaluate((image: HTMLImageElement) => image.naturalWidth)).toBe(width)
        await photo.getByRole('button', { name: 'Close' }).click()
        await expect(photo).toBeHidden()
      }
      await expect(log(page).getByText('Desktop preview', { exact: true })).toBeVisible()
      await expect(log(page).getByRole('link', { name: 'Other preview' })).toHaveAttribute('href', 'https://example.test/other.png')
      expect(remoteRequests).toEqual([])
    })

    test('an unavailable tool image leaves the other photo usable', async ({ page }) => {
      const talk = await codexTalk()
      const records = capture.map((record) => JSON.stringify({ ...record, timestamp: now() })).join('\n')
      talk.raw(records.replace(/data:image\/png;base64,[^"]+/, 'https://example.test/unavailable.png') + '\n')
      await open(page, talk)
      const conversation = log(page)
      await expect(conversation.getByText('A photo that cannot be shown here')).toBeVisible()
      const thumbnail = conversation.getByRole('link', { name: 'Open the photo' })
      await expect(thumbnail).toHaveCount(1)
      await thumbnail.click()
      await expect(page.getByRole('dialog', { name: 'Photo', exact: true }).locator('img')).toBeVisible()
    })
  })
}
