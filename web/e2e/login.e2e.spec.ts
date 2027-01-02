import { test, expect, type Page } from '@playwright/test'
import encodeQR from 'qr'
import { kill, launch, loadState, loginCode } from './helpers'

// A browser without a login, from the link of "sessionbay login" to the app and back out, and what
// the pages' content security policy lets through.

test.use({ storageState: { cookies: [], origins: [] } })

const button = (page: Page) => page.getByRole('button', { name: 'Log in' })
const field = (page: Page) => page.getByLabel('Login code')
const home = (page: Page) => page.getByRole('heading', { level: 1, name: 'Overview' })

/** Errors of the page, the content security policy's refusals among them. */
function watch(page: Page): string[] {
  const errors: string[] = []
  page.on('pageerror', (error) => errors.push(error.message))
  page.on('console', (message) => {
    if (/content security policy/i.test(message.text())) errors.push(message.text())
  })
  return errors
}

test('@small the link of a code fills the field, and only the button logs in', async ({ page }) => {
  const { baseURL } = loadState()
  const { code } = loginCode()
  const errors = watch(page)
  const posts: string[] = []
  page.on('request', (request) => request.method() === 'POST' && posts.push(request.url()))

  await page.goto(`${baseURL}/login#code=${code}`)
  await expect(field(page)).toHaveValue(code)
  expect(page.url()).toBe(`${baseURL}/login`)
  await page.waitForTimeout(500)
  expect(posts).toEqual([])

  await button(page).click()
  await expect(home(page)).toBeVisible()
  expect(errors).toEqual([])
  // The login holds over a reload, in a cookie that no script reads.
  await page.reload()
  await expect(home(page)).toBeVisible()
  expect(await page.evaluate(() => document.cookie)).toBe('')
})

test('a page asked for without a login comes back after it, and a code works once', async ({ page, browser }) => {
  const { baseURL } = loadState()
  const session = await launch('claude', 'asked for')
  await page.goto(`${baseURL}/sessions/${session.id}`)
  await expect(page).toHaveURL(`${baseURL}/login`)
  const { code } = loginCode()
  await field(page).fill(code.toLowerCase())
  await button(page).click()
  await expect(page).toHaveURL(`${baseURL}/sessions/${session.id}`)
  await expect(page.getByRole('heading', { level: 1, name: /asked for/ }).first()).toBeAttached()

  const other = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  const second = await other.newPage()
  await second.goto(`${baseURL}/login#code=${code}`)
  await button(second).click()
  await expect(second.getByRole('alert')).toContainText('wrong, used or too old')
  await expect(second).toHaveURL(`${baseURL}/login`)
  await other.close()
  await kill(session.id)
})

test('a direct pull request link keeps its selection through login', async ({ page }) => {
  const { baseURL } = loadState()
  const github = 'https://github.com/acme/shop/pull/33'
  const native = `${baseURL}/pulls?pr=${encodeURIComponent(github)}`
  await page.goto(native)
  await expect(page).toHaveURL(`${baseURL}/login`)
  const { code } = loginCode()
  await field(page).fill(code)
  await button(page).click()
  const detail = page.getByRole('region', { name: 'Pull request details' })
  await expect(detail.getByRole('heading', { name: 'acme/shop #33' })).toBeVisible()
  await expect(page).toHaveURL(native)
  await expect(detail.getByRole('link', { name: 'Open on GitHub' })).toHaveAttribute('href', github)
})

test('a link pasted into a tab that shows the login page fills in its code', async ({ page }) => {
  const { baseURL } = loadState()
  await page.goto(`${baseURL}/login`)
  await expect(field(page)).toHaveValue('')
  await expect(page.getByRole('note')).toHaveCount(0)
  const { code } = loginCode()
  await page.goto(`${baseURL}/login#code=${code}`)
  await expect(field(page)).toHaveValue(code)
  expect(page.url()).toBe(`${baseURL}/login`)
  await button(page).click()
  await expect(home(page)).toBeVisible()
})

test('no browser logs in at a name that other programs know', async ({ page }) => {
  const { apiURL } = loadState()
  const { code } = loginCode()
  for (const address of [apiURL, apiURL.replace('127.0.0.1', 'localhost'), apiURL.replace('127.0.0.1', 'sessionbay.localhost')]) {
    await page.goto(`${address}/login#code=${code}`)
    await expect(page.getByRole('note')).toContainText('open the whole link it prints') // before anything is tried
    await button(page).click()
    await expect(page.getByRole('alert')).toContainText('open the link that "sessionbay login" prints')
  }
  expect(await page.context().cookies()).toEqual([])
})

// The private name of the printed link, which both resolve to this machine by themselves.
for (const type of ['chromium', 'firefox'] as const) {
  test(`${type}: the printed link logs in`, async ({ playwright }) => {
    const { links } = loginCode()
    const link = new URL(links[0])
    expect(link.hostname).toMatch(/^[0-9a-f]{32}\.sessionbay\.localhost$/)
    expect(link.port).toBe(new URL(loadState().baseURL).port)
    const browser = await playwright[type].launch()
    try {
      const context = await browser.newContext({ storageState: { cookies: [], origins: [] } })
      const page = await context.newPage()
      const errors = watch(page)
      await page.goto(links[0])
      await page.getByRole('button', { name: 'Log in' }).click()
      await expect(home(page)).toBeVisible()
      // The live view's WebSocket comes from the same origin, so the daemon lets it in.
      await expect.poll(() => page.evaluate(() => fetch('/api/login').then((answer) => answer.status))).toBe(204)
      expect(errors).toEqual([])
    } finally {
      await browser.close()
    }
  })
}

test('@small a phone scans the code off a screen, and only the button logs in', async ({ page, hasTouch }) => {
  const { baseURL } = loadState()
  const { code } = loginCode()
  const errors = watch(page)
  // A camera that sees the QR code of the link, so the real decoder reads a real video.
  await page.addInitScript((squares) => {
    navigator.mediaDevices.getUserMedia = async () => {
      const canvas = document.createElement('canvas')
      canvas.width = canvas.height = squares.length * 8
      const context = canvas.getContext('2d')!
      const draw = () => {
        squares.forEach((row, y) => row.forEach((dark, x) => {
          context.fillStyle = dark ? '#000' : '#fff'
          context.fillRect(x * 8, y * 8, 8, 8)
        }))
        // A canvas that does not change sends no more pictures.
        requestAnimationFrame(draw)
      }
      draw()
      return canvas.captureStream()
    }
  }, encodeQR(`${new URL(baseURL).origin}/login#code=${code}`, 'raw', { border: 4 }))

  await page.goto(`${baseURL}/login`)
  await expect(field(page)).toBeVisible()
  const scan = page.getByRole('button', { name: 'Scan QR code' })
  // A computer has nothing to hold up to the code.
  if (!hasTouch) return expect(scan).toHaveCount(0)
  await scan.click()
  await expect(field(page)).toHaveValue(code)
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await expect(button(page)).toBeFocused()
  await button(page).click()
  await expect(home(page)).toBeVisible()
  expect(errors).toEqual([])
})
