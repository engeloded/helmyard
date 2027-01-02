import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as path from 'node:path'
import * as readline from 'node:readline'
import { fileURLToPath } from 'node:url'
import { authenticate, inTerminal, kill, launch, loadState } from './helpers'
import { config, makeRun } from './setup'
import { STATE_ENV } from './state'
import { expectFocused, inPane, inTerminalOf, picker, tabBar } from './tabs'
import { claudeTalk, codexTalk, PHONE, setTheme } from './chat-talk'
import { PALETTES } from '../src/lib/palette'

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
  await expect(page.getByRole('button', { name: 'End session' }).first()).toBeVisible()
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
    run = await makeRun(() => config() + 'updates: { check: false }\n')
    socket = path.join(run.state.root, 'editor.sock')
    const dir = path.join(run.state.env.SESSIONBAY_DATA_DIR, 'editor')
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
    const file = path.join(loadState().env.SESSIONBAY_DATA_DIR, 'editor/data/data/Machine/settings.json')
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
    const tabs = (await tabBar(page).boundingBox())!
    expect(tabs.y).toBe(0)
    expect(box.y).toBe(tabs.y + tabs.height)
    const back = page.getByRole('main').getByRole('button', { name: 'Back', exact: true })
    await expect(back).toBeInViewport()
    const backBox = (await back.boundingBox())!
    expect(backBox.x + backBox.width).toBeLessThanOrEqual(box.x)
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

  test('the rail wears the side colour of each palette, with no scene behind it', async ({ page }) => {
    await authenticate(page)
    await page.getByRole('link', { name: 'Editor' }).click()
    await expect(frame(page).locator('#socket')).toHaveText('open')
    for (const palette of Object.keys(PALETTES)) {
      await page.evaluate((name) => { document.documentElement.dataset.palette = name }, palette)
      for (const theme of ['light', 'dark'] as const) {
        await setTheme(page, theme)
        await page.waitForTimeout(400) // the colours fade
        const seen = await page.evaluate(() => {
          const probe = document.body.appendChild(document.createElement('div'))
          probe.style.backgroundColor = 'var(--side-2)'
          const side = getComputedStyle(probe).backgroundColor
          probe.remove()
          const rail = getComputedStyle(document.querySelector('[data-editor-rail]')!).backgroundColor
          const cove = document.querySelector('.cove')
          return { side: rail === side, solid: rail.startsWith('rgb('), scene: !!cove && getComputedStyle(cove).display !== 'none' }
        })
        expect(seen, `${palette} ${theme}`).toEqual({ side: true, solid: true, scene: false })
      }
    }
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
    await page.goto(baseURL + '/sessions')
    const roster = page.getByRole('main')
    await roster.getByRole('button', { name: 'Actions for two windows' }).click()
    const [other] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'Open in new window' }).click()])
    await expect(other).toHaveURL(`${baseURL}/sessions/${session.id}`)
    await expect(other.getByRole('heading', { name: /two windows/ })).toBeVisible()
    await other.close()
    const [clicked] = await Promise.all([context.waitForEvent('page'), roster.getByRole('link', { name: 'Open session two windows' }).click({ modifiers: ['Shift'] })])
    await expect(clicked).toHaveURL(`${baseURL}/sessions/${session.id}`)
    await expect(page).toHaveURL(baseURL + '/sessions')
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
      await expect(page.getByText('sessionbay editor status')).toBeVisible()
      expect((await page.goto(baseURL + '/vscode/'))?.status()).toBe(502)
    } finally {
      await startFake()
    }
  })

  test('on a phone it fits between Back and the dock', async ({ browser }) => {
    const context = await browser.newContext({ viewport: { width: 390, height: 664 }, isMobile: true, hasTouch: true })
    await context.addCookies(run.cookies)
    const page = await context.newPage()
    await page.goto(loadState().baseURL + '/editor')
    await expect(frame(page).locator('#socket')).toHaveText('open')
    const header = page.getByRole('banner')
    const back = header.getByRole('button', { name: 'Back', exact: true })
    await expect(back).toBeInViewport({ ratio: 1 })
    const editor = (await page.locator('iframe[title="VS Code"]').boundingBox())!
    const dock = (await page.getByRole('navigation', { name: 'Mobile primary' }).boundingBox())!
    const top = (await header.boundingBox())!
    expect(editor.y).toBe(top.y + top.height)
    expect(editor.y + editor.height).toBeLessThanOrEqual(dock.y)
    expect(dock.y - editor.y - editor.height).toBeLessThan(24)
    await back.tap()
    await expect(page).toHaveURL(loadState().baseURL + '/')
    await context.close()
  })

  test.describe('a session that works in a worktree', () => {
    let tree: string
    const git = (...args: string[]) =>
      cp.execFileSync('git', ['-C', loadState().work, '-c', 'user.name=e2e', '-c', 'user.email=e2e@example.invalid', '-c', 'commit.gpgsign=false', ...args], { env: { PATH: process.env.PATH, HOME: loadState().home } })
    const opens = () => `/vscode/?${new URLSearchParams({ folder: tree })}`

    test.beforeAll(() => {
      const { work } = loadState()
      tree = path.join(path.dirname(work), 'feat-x')
      git('init', '-q', '-b', 'main')
      git('commit', '-qm', 'first', '--allow-empty')
      git('worktree', 'add', '-q', '-b', 'feat-x', tree)
    })

    async function claudeInTree() {
      const talk = await claudeTalk()
      talk.user('Do it in a worktree')
      talk.entry('user', { content: [{ type: 'tool_result', tool_use_id: 't', content: '' }] }, {
        toolUseResult: { filePath: path.join(tree, 'a.txt'), structuredPatch: [{ oldStart: 1, oldLines: 0, newStart: 1, newLines: 1, lines: ['+a'] }] },
      })
      return talk
    }

    test('Changes opens the worktree here or in a new window', async ({ page, context }, info) => {
      const talk = await claudeInTree()
      const { baseURL } = loadState()
      await page.goto(`${baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      const link = page.getByRole('link', { name: 'Open feat-x in VS Code' })
      await expect(page.getByText('Editor opens feat-x')).toBeVisible()
      await expect(link).toHaveAttribute('href', `/editor?${new URLSearchParams({ folder: tree, session: talk.id })}`)
      const [fromChanges] = await Promise.all([context.waitForEvent('page'), page.getByRole('button', { name: 'Open editor in new window', exact: true }).click()])
      await expect(frame(fromChanges).locator('#url')).toHaveText(opens())
      await fromChanges.close()
      await page.screenshot({ path: info.outputPath('desktop.png') })
      await link.click()
      await expect(frame(page).locator('#url')).toHaveText(opens())

      // The menu of the row asks for the folder only once it is chosen.
      await page.goto(baseURL + '/')
      await page.getByRole('button', { name: /^Actions for session in work/ }).first().click()
      const [fromList] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'Open editor in new window' }).click()])
      await expect(frame(fromList).locator('#url')).toHaveText(opens())
      await expect(fromList).toHaveURL(`${baseURL}/editor?${new URLSearchParams({ folder: tree })}`)
      await fromList.close()
      await kill(talk.id)
    })

    test('another worktree can be chosen, and the session keeps it', async ({ page }, info) => {
      const talk = await claudeInTree()
      const { baseURL, work } = loadState()
      await page.goto(`${baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      const choose = page.getByRole('button', { name: 'Choose the folder of the editor' }).first()
      await choose.click()
      await page.screenshot({ path: info.outputPath('choose.png'), animations: 'disabled' })
      await page.getByRole('menuitemradio', { name: /main checkout/ }).click()
      // The page shows the choice at once, and still does when it is loaded anew.
      const main = page.getByRole('link', { name: 'Open the folder in VS Code', exact: true })
      const toMain = `/editor?${new URLSearchParams({ folder: work, session: talk.id })}`
      await expect(main).toHaveAttribute('href', toMain)
      await page.goto(`${baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      await expect(main).toHaveAttribute('href', toMain)
      await choose.click()
      await page.getByRole('menuitemradio', { name: /Automatic/ }).click()
      await expect(page.getByRole('link', { name: 'Open feat-x in VS Code' })).toBeVisible()
      await kill(talk.id)
    })

    test('Split opens the worktree beside the session', async ({ page }) => {
      const talk = await claudeInTree()
      const { baseURL } = loadState()
      await page.goto(`${baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: 'Split', exact: true }).click()
      await page.getByRole('menuitem', { name: 'Editor in feat-x' }).click()
      await expect(inPane(page, 'feat-x · editor').frameLocator('iframe[title="VS Code"]').locator('#url')).toHaveText(opens())
      // The address of the window has the folder that was found, for a reload to bring it back.
      await expect(page).toHaveURL(`${baseURL}/editor?${new URLSearchParams({ folder: tree })}`)
      await kill(talk.id)
    })

    test('many worktrees are chosen with the keyboard', async ({ page }, info) => {
      const extra = Array.from({ length: 12 }, (_, i) => path.join(path.dirname(loadState().work), `keys-${i}`))
      extra.forEach((folder, i) => git('worktree', 'add', '-q', '-b', `keys-${i}`, folder))
      const talk = await claudeInTree()
      await page.goto(`${loadState().baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      await page.getByRole('button', { name: 'Choose the folder of the editor' }).first().focus()
      await page.keyboard.press('Enter')
      const filter = page.getByRole('textbox', { name: 'Filter the worktrees' })
      await expect(filter).toBeFocused()
      await page.getByRole('menuitemradio', { name: /main checkout/ }).hover()
      await page.keyboard.type('keys-11')
      await expect(filter).toHaveValue('keys-11')
      await page.screenshot({ path: info.outputPath('desktop-many.png'), animations: 'disabled' })
      await page.keyboard.press('ArrowDown')
      await expect(page.getByRole('menuitemradio', { name: /^Automatic/ })).toBeFocused()
      await page.keyboard.press('ArrowDown')
      await expect(page.getByRole('menuitemradio', { name: /keys-11/ })).toBeFocused()
      await page.keyboard.press('Enter')
      await expect(page.getByRole('link', { name: 'Open keys-11 in VS Code' })).toBeVisible()
      await kill(talk.id)
      extra.forEach((folder) => git('worktree', 'remove', '--force', folder))
    })

    test('many worktrees are filtered, and fit a phone', async ({ browser }, info) => {
      const extra = Array.from({ length: 12 }, (_, i) => path.join(path.dirname(loadState().work), `many-${i}`))
      extra.forEach((folder, i) => git('worktree', 'add', '-q', '-b', `many-${i}`, folder))
      const talk = await claudeInTree()
      const context = await browser.newContext(PHONE)
      await context.addCookies(run.cookies)
      const page = await context.newPage()
      await page.goto(`${loadState().baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      await page.getByRole('button', { name: 'Choose the folder of the editor' }).click()
      const menu = page.getByRole('menu')
      await expect(menu).toBeInViewport({ ratio: 1 })
      await page.screenshot({ path: info.outputPath('phone-many.png'), animations: 'disabled' })
      await page.getByRole('textbox', { name: 'Filter the worktrees' }).pressSequentially('many-11')
      await expect(page.getByRole('menuitemradio')).toHaveCount(2)
      await page.getByRole('menuitemradio', { name: /many-11/ }).click()
      await expect(page.getByRole('link', { name: 'Open many-11 in VS Code' })).toBeVisible()
      await context.close()
      await kill(talk.id)
      extra.forEach((folder) => git('worktree', 'remove', '--force', folder))
    })

    test('on a phone the folder is named, and nothing sticks out', async ({ browser }, info) => {
      const talk = await claudeInTree()
      const context = await browser.newContext(PHONE)
      await context.addCookies(run.cookies)
      const page = await context.newPage()
      await page.goto(`${loadState().baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      const named = page.getByRole('link', { name: 'Open feat-x in VS Code' })
      await expect(named).toBeVisible()
      await page.screenshot({ path: info.outputPath('phone-changes.png'), animations: 'disabled' })
      await page.getByRole('button', { name: 'Choose the folder of the editor' }).click()
      await expect(page.getByRole('menuitemradio', { name: /main checkout/ })).toBeInViewport()
      await page.screenshot({ path: info.outputPath('phone-choose.png'), animations: 'disabled' })
      await page.keyboard.press('Escape')
      await expect(page.getByText('Editor opens feat-x')).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true)
      await page.screenshot({ path: info.outputPath('phone.png'), animations: 'disabled' })
      await page.getByRole('link', { name: 'Open feat-x in VS Code' }).click()
      await expect(frame(page).locator('#url')).toHaveText(opens())
      await context.close()
      await kill(talk.id)
    })

    test('Codex does too, and a removed worktree opens the folder of the session', async ({ page }) => {
      const talk = await codexTalk()
      const { baseURL, work } = loadState()
      talk.user('Do it in a worktree')
      talk.raw(`${JSON.stringify({ timestamp: new Date().toISOString(), type: 'event_msg', payload: { type: 'item_completed', item: { type: 'CommandExecution', id: 'c', cwd: `file://${tree}`, command: ['bash', '-lc', 'ls'], parsed_cmd: [] } } })}\n`)
      await page.goto(`${baseURL}/sessions/${talk.id}`)
      await page.getByRole('button', { name: /^Git/ }).click()
      await expect(page.getByRole('link', { name: 'Open feat-x in VS Code' })).toBeVisible()
      git('worktree', 'remove', '--force', tree)
      await page.reload()
      await page.getByRole('button', { name: /^Git/ }).click()
      await expect(page.getByRole('link', { name: 'Open the folder in VS Code', exact: true })).toHaveAttribute('href', `/editor?${new URLSearchParams({ folder: work, session: talk.id })}`)
      await kill(talk.id)
    })
  })

  // The last one: it ends the login of the run.
  test('a logout cuts it off', async ({ page, context }) => {
    const { baseURL } = await authenticate(page)
    const editor = await context.newPage()
    await editor.goto(baseURL + '/vscode/')
    await expect(editor.locator('#socket')).toHaveText('open')
    await page.getByRole('button', { name: 'More', exact: true }).click()
    await page.getByRole('menuitem', { name: 'Log out' }).click()
    await expect(page).toHaveURL(baseURL + '/login')
    await expect(editor.locator('#socket')).toHaveText('closed')
    expect((await editor.goto(baseURL + '/vscode/'))?.status()).toBe(401)
    await editor.getByRole('link', { name: 'Log in' }).click()
    await expect(editor).toHaveURL(baseURL + '/login')
  })
})
