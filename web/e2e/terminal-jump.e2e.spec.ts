import { chromium, expect, firefox, test, webkit, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { openViewer, rigTmux } from './agent-terminal'
import { claudeTalk, PHONE, type Talk } from './chat-talk'
import { daemonApi, inTerminal, kill, loadState, tmux, type SessionRow } from './helpers'
import { STORAGE_ENV } from './state'

// Jumping between the user's messages and file names as links, in the own view.

const DESKTOP = { viewport: { width: 1280, height: 860 } }

/** Writes into a pane as its program would. */
function print(name: string, lines: string[]) {
  const tty = tmux('display-message', '-p', '-t', `=${name}:`, '#{pane_tty}').trim()
  fs.writeFileSync(tty, `\r\n${lines.map((line) => `${line}\r\n`).join('')}`)
}

const filler = (what: string, count: number) => Array.from({ length: count }, (_, n) => `  ${what} ${n + 1}`)
const ASKED = ['Please make the sign-in page send people back to where they were', 'continue', 'Now add a test for it', 'continue']

/** An agent's session that has had those four messages, with long answers between. */
async function conversation(): Promise<Talk> {
  const talk = await claudeTalk()
  for (const [n, text] of ASKED.entries()) {
    talk.user(text)
    talk.agent(`Answer ${n + 1}.`)
    // The agent repeats the words, which must not mislead.
    print(talk.tmux, [`❯ ${text}`, '', `● Answer ${n + 1}. You said:`, `  ❯ ${text}`, `  ${text}`, `${text}`, ...filler(`answer ${n + 1} line`, 80), ''])
  }
  print(talk.tmux, ['● The change is in src/auth/redirect.ts:12 and README.md, see v1.2.3.', '', '─'.repeat(40), '❯ continue', '─'.repeat(40)])
  return talk
}

const bar = (page: Page) => page.locator('[data-jump]')
const shown = (page: Page) => bar(page).getByRole('button', { name: 'Go to this message' })
const up = (page: Page) => bar(page).getByRole('button', { name: 'Previous message' })
const down = (page: Page) => bar(page).getByRole('button', { name: 'Next message' })
/** The text of the first row in view. */
const top = (page: Page) =>
  page.evaluate(() => {
    const term = (window as any).__sessionbayXterm
    return term.buffer.active.getLine(term.buffer.active.viewportY).translateToString(true) as string
  })
const grid = (page: Page) => page.evaluate(() => `${(window as any).__sessionbayXterm.cols}x${(window as any).__sessionbayXterm.rows}`)

async function walk(page: Page, press: (direction: 'up' | 'down') => Promise<void>) {
  await expect(shown(page)).toContainText('continue')
  for (const wanted of [...ASKED].reverse()) {
    await press('up')
    await expect.poll(() => top(page)).toBe(`❯ ${wanted}`.slice(0, (await grid(page)).split('x').map(Number)[0]).trimEnd())
    await expect(shown(page)).toContainText(wanted)
  }
  await press('down')
  await expect(shown(page)).toContainText(ASKED[1])
}

async function viewer(browser: Browser, talk: Talk, options: BrowserContextOptions = DESKTOP) {
  const page = await openViewer(browser, { id: talk.id, tmuxName: talk.tmux, log: '' }, options)
  // The chat is the first view of an agent's session on some screens.
  await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
  return page
}

for (const engine of [chromium, firefox, webkit]) {
  test.describe(engine.name(), () => {
    let browser: Browser
    test.beforeAll(async () => void (browser = await engine.launch()))
    test.afterAll(async () => void (await browser.close()))

    test('jumps between messages by button and by key, after a resize and a reload', async () => {
      const talk = await conversation()
      const page = await viewer(browser, talk)
      const mod = (await page.evaluate(() => /Mac/.test(navigator.platform))) ? 'Meta' : 'Control'
      await walk(page, (direction) => (direction === 'up' ? up(page).click() : down(page).click()))

      await page.evaluate(() => (window as any).__sessionbayXterm.scrollToBottom())
      const wide = await grid(page)
      await page.setViewportSize({ width: 900, height: 700 })
      await expect.poll(() => grid(page)).not.toBe(wide)
      await walk(page, (direction) => page.keyboard.press(`${mod}+Arrow${direction === 'up' ? 'Up' : 'Down'}`))

      await page.reload()
      await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
      await walk(page, (direction) => (direction === 'up' ? up(page).click() : down(page).click()))
      await page.context().close()
    })

    test('reaches a message in history that is not loaded yet', async () => {
      const talk = await claudeTalk()
      talk.user('The first of all')
      talk.agent('Yes.')
      print(talk.tmux, ['❯ The first of all', '', ...filler('long answer line', 6000)])
      const page = await viewer(browser, talk)
      // Only when the end of the history is there and written is there a top to get to.
      await expect
        .poll(() =>
          page.evaluate(() => {
            const buffer = (window as any).__sessionbayXterm.buffer.active
            return Array.from({ length: buffer.length }, (_, row) => buffer.getLine(row).translateToString(true).trimEnd()).includes('  long answer line 6000')
          }),
        )
        .toBe(true)
      await page.evaluate(() => new Promise<void>((written) => (window as any).__sessionbayXterm.write('', written)))
      await expect(up(page)).toBeDisabled()
      const mod = (await page.evaluate(() => /Mac/.test(navigator.platform))) ? 'Meta' : 'Control'
      // Nothing is known of it yet: the reader gets to the top, which loads the rest.
      await page.evaluate(() => (window as any).__sessionbayXterm.scrollToTop())
      await expect(up(page)).toBeEnabled()
      await page.keyboard.press(`${mod}+ArrowUp`)
      await expect.poll(() => top(page)).toBe('❯ The first of all')
      await page.context().close()
    })

    test('makes file names links to the editor', async () => {
      const talk = await conversation()
      const context = await browser.newContext({ ...DESKTOP, storageState: process.env[STORAGE_ENV] })
      await inTerminal(context, { id: talk.id })
      await context.route('**/api/healthz*', async (route) => {
        const answer = await route.fetch()
        await route.fulfill({ response: answer, json: { ...(await answer.json()), editor: { installed: true, running: false } } })
      })
      const page = await context.newPage()
      await page.goto(`${loadState().baseURL}/sessions/${talk.id}?view=terminal`)
      await expect(bar(page)).toBeVisible()
      await expect(shown(page)).toContainText('continue')
      const at = await page.evaluate(() => {
        const term = (window as any).__sessionbayXterm
        const buffer = term.buffer.active
        const box = document.querySelector('.xterm-screen')!.getBoundingClientRect()
        for (let row = 0; row < term.rows; row++) {
          const col = buffer.getLine(buffer.viewportY + row).translateToString(true).indexOf('src/auth')
          if (col >= 0) return { x: box.x + ((col + 4) * box.width) / term.cols, y: box.y + ((row + 0.5) * box.height) / term.rows }
        }
        return null
      })
      await page.mouse.move(at!.x, at!.y)
      await expect(page.locator('.xterm-cursor-pointer')).toHaveCount(1)
      await page.mouse.click(at!.x, at!.y)
      await expect(page).toHaveURL(/\/editor\?/)
      const url = new URL(page.url())
      expect(url.searchParams.get('file')).toBe(path.join(loadState().work, 'src/auth/redirect.ts'))
      expect(url.searchParams.get('line')).toBe('12')
      await context.close()
    })

    test('has the bar over the terminal on a phone', async () => {
      const talk = await conversation()
      const page = await viewer(browser, talk, engine === firefox ? { viewport: PHONE.viewport, hasTouch: true } : PHONE)
      await expect(shown(page)).toContainText('continue')
      const barBox = (await bar(page).boundingBox())!
      const screenBox = (await page.locator('.xterm-screen').boundingBox())!
      expect(barBox.y + barBox.height).toBeLessThanOrEqual(screenBox.y)
      await up(page).tap()
      await expect.poll(() => top(page)).toMatch(/^❯ continue/)
      await up(page).tap()
      await expect.poll(() => top(page)).toMatch(/^❯ Now add a test/)
      await page.context().close()
    })

    test('jumps between the commands of a shell that marks them, and has no bar for one that does not', async () => {
      const { session: row } = await daemonApi().post<{ session: SessionRow }>('/sessions', { shell: true, cwd: loadState().work })
      const session = { id: row.id, tmuxName: row.tmux_session, log: '' }
      await expect.poll(() => rigTmux(session, 'capture-pane', '-p', '-t', session.tmuxName)).not.toBe('')
      rigTmux(session, 'send-keys', '-t', session.tmuxName, `PS1='$ '; clear`, 'Enter')
      const page = await openViewer(browser, session, DESKTOP)
      await expect(page.locator('[data-terminal][data-view="own"]')).toBeVisible()
      await expect(bar(page)).toHaveCount(0)
      const marked = (command: string) => [`\x1b]133;A\x07$ ${command}`, `\x1b]133;C\x07output of ${command}`, ...filler(command, 60)]
      print(session.tmuxName, [...marked('make build'), ...marked('make test')])
      await expect(shown(page)).toContainText('$ make test')
      await up(page).click()
      await expect.poll(() => top(page)).toBe('$ make test')
      await up(page).click()
      await expect.poll(() => top(page)).toBe('$ make build')
      // A resize draws the terminal anew, which keeps the marks.
      await page.setViewportSize({ width: 1000, height: 700 })
      await expect.poll(() => grid(page)).not.toMatch(/^1\d\dx4/)
      await expect(up(page)).toBeEnabled()
      await page.evaluate(() => (window as any).__sessionbayXterm.scrollToBottom())
      await expect(shown(page)).toContainText('$ make test')
      await page.context().close()
      await kill(session.id)
    })
  })
}
