import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import * as readline from 'node:readline'
import { fileURLToPath } from 'node:url'
import { authenticate, inTerminal, kill, launch, loadState } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'
import { expectFocused, inPane, inTerminalOf, picker } from './tabs'

// VS Code's place in the app against a stand-in for it (fake-editor.mjs): never Microsoft's
// program. The daemon is one of its own, so that the other specs have none installed.

const FAKE = path.join(path.dirname(fileURLToPath(import.meta.url)), 'fake-editor.mjs')

test('@small without VS Code there is no entry, no button and no page', async ({ page }) => {
  const session = await launch('shell', 'no editor')
  const { baseURL } = await authenticate(page)
  await expect(page.getByRole('link', { name: 'no editor' }).first()).toBeVisible() // the page is filled
  await expect(page.getByRole('link', { name: 'Editor', exact: true })).toHaveCount(0)
  await inTerminal(page, session)
  await page.goto(`${baseURL}/sessions/${session.id}`)
  await expect(page.getByRole('button', { name: 'Kill' }).first()).toBeVisible()
  await expect(page.getByRole('link', { name: 'Open in editor' })).toHaveCount(0)
  await page.goto(baseURL + '/editor')
  await expect(page.getByRole('heading', { name: 'Page not found' })).toBeVisible()
  expect((await page.goto(baseURL + '/vscode/'))?.status()).toBe(404)
  await kill(session.id)
})

interface Sent {
  method: string
  url: string
  headers: Record<string, string>
}

test.describe('with VS Code', () => {
  let run: Awaited<ReturnType<typeof makeRun>>
  let fake: cp.ChildProcessWithoutNullStreams | undefined
  let shared: string | undefined
  let socket: string
  const sent: Sent[] = []

  async function startFake() {
    fs.rmSync(socket, { force: true })
    const child = cp.spawn(process.execPath, [FAKE, socket], { env: {} })
    fake = child
    child.stderr.resume()
    await new Promise<void>((done, fail) => {
      child.once('exit', (code) => fail(new Error(`the fake editor ended: ${code}`)))
      readline.createInterface({ input: child.stdout }).on('line', (line) => {
        if (line === 'ready') done()
        else sent.push(JSON.parse(line) as Sent)
      })
    })
  }

  async function stopFake() {
    const child = fake
    fake = undefined
    if (!child || child.exitCode !== null) return
    const ended = new Promise((done) => child.once('exit', done))
    child.kill('SIGKILL')
    await ended
    fs.rmSync(socket, { force: true })
  }

  test.beforeAll(async () => {
    shared = process.env[STATE_ENV]
    run = await makeRun(() => config())
    socket = path.join(run.state.root, 'editor.sock')
    const dir = path.join(run.state.env.HELMYARD_DATA_DIR, 'editor')
    fs.mkdirSync(dir, { mode: 0o700 })
    fs.writeFileSync(path.join(dir, 'installed.json'), JSON.stringify({ version: '0.0.1', socket }), { mode: 0o600 })
    await startFake()
  })

  test.afterAll(async () => {
    await stopFake()
    await run?.teardown()
    if (shared !== undefined) process.env[STATE_ENV] = shared
  })

  test.beforeEach(async ({ context }) => {
    await context.clearCookies()
    await context.addCookies(run.cookies)
  })

  const frame = (page: Page) => page.frameLocator('iframe[title="VS Code"]')
  const settings = () => {
    const file = path.join(loadState().env.HELMYARD_DATA_DIR, 'editor/data/data/Machine/settings.json')
    return (JSON.parse(fs.readFileSync(file, 'utf8')) as Record<string, string>)['workbench.colorTheme']
  }

  test('it opens from the menu, follows both themes and never sees the login', async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', (error) => errors.push(error.message))
    page.on('console', (message) => /content security policy/i.test(message.text()) && errors.push(message.text()))
    await authenticate(page)
    await page.getByRole('link', { name: 'Editor' }).click()
    await expect(frame(page).getByRole('heading', { name: 'Fake editor' })).toBeVisible()
    await expect(frame(page).locator('#url')).toHaveText('/vscode/')
    await expect(frame(page).locator('#socket')).toHaveText('open')
    expect(settings()).toBe('Dark 2026')
    const box = (await page.locator('iframe[title="VS Code"]').boundingBox())!
    const header = (await page.getByRole('banner').boundingBox())!
    expect(box.y).toBe(header.y + header.height)
    expect(box.y + box.height).toBe(page.viewportSize()!.height)

    await page.getByRole('button', { name: 'Switch to light mode' }).click()
    await expect.poll(settings).toBe('Light 2026')
    await expect(frame(page).locator('#socket')).toHaveText('open')
    await page.reload()
    await expect(frame(page).locator('#socket')).toHaveText('open')
    expect(settings()).toBe('Light 2026')

    expect(errors).toEqual([])
    expect(sent.some((request) => request.url === '/vscode/ws')).toBe(true)
    const all = JSON.stringify(sent)
    for (const cookie of run.cookies) {
      expect(all.includes(cookie.value) || all.includes(cookie.name)).toBe(false)
    }
    expect(sent.every((request) => request.headers.host === new URL(run.state.baseURL).host)).toBe(true)
  })

  test("it opens on a session's folder", async ({ page }) => {
    const session = await launch('shell', 'with a folder')
    const { baseURL, work } = loadState()
    await inTerminal(page, session)
    await page.goto(`${baseURL}/sessions/${session.id}`)
    await page.getByRole('link', { name: 'Open in editor' }).click()
    await expect(frame(page).locator('#url')).toHaveText(`/vscode/?${new URLSearchParams({ folder: work })}`)
    await kill(session.id)
  })

  test('it opens in a window of its own, beside the session, still logged in', async ({ page, context }) => {
    const session = await launch('shell', 'two windows')
    const { baseURL, work } = loadState()
    const folder = `/vscode/?${new URLSearchParams({ folder: work })}`
    await inTerminal(page, session)
    await page.goto(`${baseURL}/sessions/${session.id}`)
    const [editor] = await Promise.all([context.waitForEvent('page'), page.getByRole('button', { name: 'Editor in new window', exact: true }).click()])
    await expect(frame(editor).locator('#url')).toHaveText(folder)
    await expect(page).toHaveURL(`${baseURL}/sessions/${session.id}`)
    await editor.close()

    // From the list: the menu of the row, and a click with the key for another window on the row itself.
    await page.goto(baseURL + '/')
    await page.getByRole('button', { name: 'Actions for two windows' }).click()
    const [other] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'Open in new window' }).click()])
    await expect(other).toHaveURL(`${baseURL}/sessions/${session.id}`)
    await expect(other.getByRole('heading', { name: /two windows/ })).toBeVisible()
    await other.close()
    const [clicked] = await Promise.all([context.waitForEvent('page'), page.getByRole('link', { name: 'Open session two windows' }).click({ modifiers: ['Shift'] })])
    await expect(clicked).toHaveURL(`${baseURL}/sessions/${session.id}`)
    await expect(page).toHaveURL(baseURL + '/')
    await clicked.close()
    await kill(session.id)
  })

  test('it stands beside its session, and the keys of the panes work in it', async ({ page }) => {
    const errors: string[] = []
    page.on('pageerror', (error) => errors.push(error.message))
    page.on('console', (message) => /content security policy|x-frame-options/i.test(message.text()) && errors.push(message.text()))
    const session = await launch('shell', 'quayside')
    const { baseURL, work } = loadState()
    await inTerminal(page, session)
    await page.goto(`${baseURL}/sessions/${session.id}`)
    await expect(page.locator('.xterm')).toBeVisible()
    await page.getByRole('button', { name: 'Split', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Editor in this folder' }).click()
    const name = `${path.basename(work)} · editor`
    const editor = inPane(page, name).frameLocator('iframe[title="VS Code"]')
    await expect(editor.locator('#url')).toHaveText(`/vscode/?${new URLSearchParams({ folder: work })}`)
    await expect(editor.locator('#socket')).toHaveText('open')
    await expect(page).toHaveURL(/\/editor\?folder=/)

    // A click in VS Code is one in its pane, two frames down.
    await inPane(page, 'quayside').locator('.xterm-screen').click()
    await expectFocused(page, 'quayside')
    await editor.getByRole('heading', { name: 'Fake editor' }).click()
    await expectFocused(page, name)
    // These arrows are its own; the brackets are not.
    await page.keyboard.press('Alt+Shift+ArrowLeft')
    await expectFocused(page, name)
    await page.keyboard.press('Alt+Shift+BracketLeft')
    await inTerminalOf(page, 'quayside')
    await editor.getByRole('heading', { name: 'Fake editor' }).click()
    await page.keyboard.press('Alt+Shift+KeyS')
    await expect(picker(page)).toBeFocused()
    await expect(page.getByRole('option', { name: /^Editor/ })).toBeVisible()
    await page.keyboard.press('Escape')
    // It keeps its connection while the others come and go.
    await expect(editor.locator('#socket')).toHaveText('open')
    expect(errors).toEqual([])
    await kill(session.id)
  })

  test('the service worker leaves it alone', async ({ page }) => {
    const { baseURL } = await authenticate(page)
    await page.evaluate(() => navigator.serviceWorker.ready.then(() => undefined))
    await page.reload()
    await expect.poll(() => page.evaluate(() => navigator.serviceWorker.controller !== null)).toBe(true)
    const answer = await page.goto(baseURL + '/vscode/?folder=/tmp')
    expect(answer?.status()).toBe(200)
    expect(answer?.fromServiceWorker()).toBe(false)
    await expect(page.getByRole('heading', { name: 'Fake editor' })).toBeVisible()
  })

  test('while it does not run, the page says how to check it', async ({ page }) => {
    await stopFake()
    try {
      const { baseURL } = await authenticate(page)
      await page.getByRole('link', { name: 'Editor' }).click()
      await expect(page.getByText('helmyard editor status')).toBeVisible()
      expect((await page.goto(baseURL + '/vscode/'))?.status()).toBe(502)
    } finally {
      await startFake()
    }
  })

  test('on a phone it ends above the dock', async ({ browser }) => {
    const context = await browser.newContext({ viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true })
    await context.addCookies(run.cookies)
    const page = await context.newPage()
    await page.goto(loadState().baseURL + '/editor')
    await expect(frame(page).locator('#socket')).toHaveText('open')
    await expect(page.getByRole('banner')).toHaveCount(0)
    const editor = (await page.locator('iframe[title="VS Code"]').boundingBox())!
    const dock = (await page.getByRole('navigation', { name: 'Mobile primary' }).boundingBox())!
    expect(editor.y).toBe(0)
    expect(editor.y + editor.height).toBeLessThanOrEqual(dock.y)
    expect(dock.y - editor.y - editor.height).toBeLessThan(24)
    await context.close()
  })

  // The last one: it ends the login of the run.
  test('a logout cuts it off', async ({ page, context }) => {
    const { baseURL } = await authenticate(page)
    const editor = await context.newPage()
    await editor.goto(baseURL + '/vscode/')
    await expect(editor.locator('#socket')).toHaveText('open')
    await page.getByRole('button', { name: 'Log out' }).click()
    await expect(page).toHaveURL(baseURL + '/login')
    await expect(editor.locator('#socket')).toHaveText('closed')
    expect((await editor.goto(baseURL + '/vscode/'))?.status()).toBe(401)
    await editor.getByRole('link', { name: 'Log in' }).click()
    await expect(editor).toHaveURL(baseURL + '/login')
  })
})
