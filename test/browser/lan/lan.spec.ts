import { readFile } from 'node:fs/promises'
import { expect, test, type Page } from '../../../web/node_modules/@playwright/test/index.mjs'
import { config, makeRun } from '../../../web/e2e/setup'
import { prepareRuntime } from '../inspector/fixture'

type Hit = { path: string; source: string; agent: string; status: number }

async function guestHits(log: string): Promise<Hit[]> {
  const lines = (await readFile(log, 'utf8')).trim().split('\n')
  expect(lines.shift()).toBe('ready')
  return lines.map((line) => JSON.parse(line))
}

async function hasFixturePixels(page: Page) {
  return page.evaluate(() => {
    const image = document.querySelector<HTMLImageElement>('img[src^="blob:"]')
    if (!image?.complete || !image.naturalWidth || !image.naturalHeight) return false
    const canvas = document.createElement('canvas')
    canvas.width = canvas.height = 1
    const context = canvas.getContext('2d')!
    const x = Math.floor(image.naturalWidth * 0.75)
    const y = Math.floor(image.naturalHeight * 0.75)
    context.drawImage(image, x, y, 1, 1, 0, 0, 1, 1)
    const pixel = context.getImageData(0, 0, 1, 1).data
    // Allow for JPEG encoding in the native screencast.
    return [24, 152, 89].every((value, index) => Math.abs(value - pixel[index]) <= 10)
  })
}

test('native Chromium reaches a distinct LAN namespace only after approval', async ({ browser }) => {
  const { HELMYARD_LAN_TARGET: url, HELMYARD_LAN_HITS: log, HELMYARD_LAN_SOURCE: source } = process.env
  if (!url || !log || !source) throw new Error('Run this test through test/browser/lan/run.sh')
  const target = new URL(url)
  const preflight = { path: target.pathname, source, agent: 'Helmyard LAN preflight', status: 200 }
  expect(await guestHits(log)).toEqual([preflight])

  const run = await makeRun(() => config())
  try {
    const { baseURL, env } = run.state
    const context = await browser.newContext({ storageState: run.storage })
    try {
      await prepareRuntime(context.request, baseURL, env.HELMYARD_DATA_DIR)
      const runtime = await (await context.request.get(baseURL + '/api/browser/runtime')).json()
      expect(runtime.version).toBe(runtime.offered)
      expect(runtime.usable).toBe(true)
      console.log(`Native Chromium ${runtime.version}, Chromium viewer ${browser.version()}`)

      const page = await context.newPage()
      await page.goto(baseURL + '/browser')
      const address = page.getByRole('textbox', { name: 'URL', exact: true })
      const approval = page.getByRole('alertdialog', { name: 'Allow access to this private address?' })
      const nativeInput = page.locator('textarea[aria-label="Chromium page input"]')
      await expect(address).toBeEditable()
      const requestAccess = async () => {
        await address.fill(target.href)
        await address.press('Enter')
        await expect(approval).toBeVisible()
        await expect(approval).toContainText(`${target.origin} at ${target.hostname}`)
        expect(await guestHits(log)).toEqual([preflight])
      }

      await requestAccess()
      await approval.getByRole('button', { name: 'Cancel', exact: true }).click()
      await expect(approval).toBeHidden()
      await expect(address).toHaveValue('')
      await expect(nativeInput).not.toHaveAccessibleDescription(/Helmyard LAN fixture/)
      expect(await hasFixturePixels(page)).toBe(false)
      await requestAccess()
      console.log('Unapproved navigation and cancellation produced no guest requests')

      await approval.getByRole('button', { name: 'Allow and open', exact: true }).click()
      await expect(approval).toBeHidden()
      await expect(address).toHaveValue(target.href)
      await expect(nativeInput).toHaveAccessibleDescription(/Helmyard LAN fixture/)
      await expect.poll(() => hasFixturePixels(page)).toBe(true)
      const requests = (await guestHits(log)).filter((hit) => hit.path === target.pathname)
      expect(requests).toEqual([
        preflight,
        { path: target.pathname, source, agent: expect.stringContaining(`Chrome/${runtime.version.split('.')[0]}.`), status: 200 },
      ])
      console.log(`Approved native Chromium rendered fixture pixels and made HTTP 200 GET ${target.pathname} from ${source}`)
    } finally {
      await context.close()
    }
  } finally {
    await run.teardown()
  }
})
