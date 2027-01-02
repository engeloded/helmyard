import { expect, test, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as path from 'node:path'
import { asksOnScreen, claudeTalk, needsPermission, now, planText, sessionURL } from './chat-talk'
import { start } from './model-talk'
import { openSessionList, authenticate, inTerminal, kill, launch, layersInHistory, loadState } from './helpers'

// The Back button of the phone, or of the browser, closes what lies on top, one layer at a time.

const SESSIONS = '/sessions'
const pathOf = (page: Page) => new URL(page.url()).pathname
const sheet = (page: Page, name?: string) => page.getByRole('dialog', { name })

/** Into a session from the home page, as the user gets there. */
async function enter(page: Page, id: string) {
  await authenticate(page)
  await openSessionList(page)
  await page.locator(`main [data-session="${id}"] a`).first().click()
  await expect.poll(() => pathOf(page)).toBe(`/sessions/${id}`)
}

async function back(page: Page) {
  await page.goBack()
  // What a Back leads to shows within a moment, and nothing may follow it.
  await page.waitForTimeout(300)
}

async function goesHome(page: Page) {
  await back(page)
  await expect.poll(() => pathOf(page)).toBe(SESSIONS)
}

test('Back closes the sheets of Chat, one layer at a time, and leaves nothing behind', async ({ page }) => {
  const talk = await start('claude')
  const chat = `/sessions/${talk.id}`
  await enter(page, talk.id)
  const log = page.getByRole('log')
  const commands = page.getByRole('button', { name: 'Commands', exact: true })
  const stays = async () => {
    await back(page)
    await expect(sheet(page)).toHaveCount(0)
    expect(pathOf(page)).toBe(chat)
    await expect(log).toBeVisible()
  }

  await commands.tap()
  await expect(sheet(page, 'Commands')).toBeVisible()
  await stays()
  await page.getByRole('button', { name: /^Model: / }).tap()
  await expect(sheet(page, 'Model')).toBeVisible()
  await stays()

  // A command that asks first is a layer on the list.
  await commands.tap()
  await sheet(page).getByRole('searchbox', { name: 'Search commands' }).fill('clear')
  await sheet(page).getByRole('button', { name: /^\/clear/ }).tap()
  await expect(page.getByRole('group', { name: 'Run /clear?' })).toBeVisible()
  await back(page)
  await expect(page.getByRole('group', { name: 'Run /clear?' })).toHaveCount(0)
  await expect(sheet(page, 'Commands')).toBeVisible()
  await stays()

  await page.getByRole('button', { name: 'Session actions' }).tap()
  await sheet(page).getByRole('button', { name: 'Files and timeline' }).tap()
  await expect(sheet(page, 'Files and timeline')).toBeVisible()
  await stays()

  // A reload forgets the sheet and keeps the way back.
  await commands.tap()
  await expect(sheet(page, 'Commands')).toBeVisible()
  await layersInHistory(page, 1)
  await page.reload()
  await expect(log).toBeVisible()
  await expect(sheet(page)).toHaveCount(0)
  await goesHome(page)

  // Closed by a tap, a sheet leaves no step behind.
  await page.locator(`main [data-session="${talk.id}"] a`).click()
  await commands.tap()
  await sheet(page).getByRole('button', { name: 'Close' }).tap()
  await expect(sheet(page)).toHaveCount(0)
  await page.waitForTimeout(300)
  await goesHome(page)

  // Leaving from inside a sheet, by its links and by its Back.
  await page.locator(`main [data-session="${talk.id}"] a`).click()
  await page.getByRole('button', { name: 'Session actions' }).tap()
  await sheet(page).getByRole('link', { name: 'Overview' }).tap()
  await expect.poll(() => pathOf(page)).toBe('/')
  await back(page)
  await expect.poll(() => pathOf(page)).toBe(chat)
  await expect(sheet(page)).toHaveCount(0)
  await goesHome(page)
  await page.locator(`main [data-session="${talk.id}"] a`).click()
  await page.getByRole('button', { name: 'Session actions' }).tap()
  await sheet(page).getByRole('button', { name: 'Back', exact: true }).tap()
  await expect.poll(() => pathOf(page)).toBe(SESSIONS)

  // Into the chat by a link: the first Back closes the sheet, not the app.
  await page.goto(sessionURL(talk.id))
  await commands.tap()
  await expect(sheet(page, 'Commands')).toBeVisible()
  await stays()
  await kill(talk.id)
})

test('Back in a menu of the agent is its own Close', async ({ page }) => {
  const talk = await start('claude')
  const chat = `/sessions/${talk.id}`
  // A browser may skip the entry before one that no tap made, so a Back adds none.
  await page.addInitScript(() => {
    const push = History.prototype.pushState
    History.prototype.pushState = function (...args) {
      ;(window as unknown as { pushed: number }).pushed = ((window as unknown as { pushed?: number }).pushed ?? 0) + 1
      return push.apply(this, args)
    }
  })
  const pushed = () => page.evaluate(() => (window as unknown as { pushed: number }).pushed)
  await enter(page, talk.id)
  const card = (name: string) => page.getByRole('region', { name, exact: true })
  await page.getByRole('button', { name: 'Commands', exact: true }).tap()
  await sheet(page).getByRole('button', { name: /^\/mcp/ }).tap()
  await card('MCP servers').getByRole('button', { name: /^docs/ }).tap()
  await expect(card('docs')).toBeVisible()
  await page.waitForTimeout(1500) // no key goes to a page that is new
  const before = await pushed()
  await back(page)
  await expect(card('MCP servers')).toBeVisible()
  expect(await pushed()).toBe(before)
  expect(pathOf(page)).toBe(chat)
  await page.waitForTimeout(1500)
  await back(page)
  await expect(card('MCP servers')).toHaveCount(0)
  expect(pathOf(page)).toBe(chat)
  await goesHome(page)
  await kill(talk.id)
})

const QUESTION = [{ question: 'Which way?', header: 'Way', options: [{ label: 'Left', description: 'The short one' }, { label: 'Right', description: 'The long one' }], multiSelect: false }]

const ASKED = {
  'permission request': async (talk: Awaited<ReturnType<typeof claudeTalk>>) => {
    const answered = await asksOnScreen(talk, { permission: 'rm -r build' })
    needsPermission(talk)
    return { answered, shows: 'rm -r build' }
  },
  plan: async (talk: Awaited<ReturnType<typeof claudeTalk>>) => {
    // Its conversation names the plan's file, so Chat shows the plan with its buttons.
    const file = path.join(loadState().home, '.claude', 'plans', `back-${talk.id}.md`)
    fs.mkdirSync(path.dirname(file), { recursive: true })
    talk.raw(`${JSON.stringify({ type: 'attachment', timestamp: now(), attachment: { type: 'plan_mode', reminderType: 'full', isSubAgent: false, planFilePath: file, planExists: false } })}\n`)
    fs.writeFileSync(file, planText('Pay once'))
    const answered = await asksOnScreen(talk, { plan: planText('Pay once'), file: path.basename(file) })
    needsPermission(talk, 'Claude Code needs your approval for the plan')
    return { answered, shows: 'Pay once' }
  },
  question: async (talk: Awaited<ReturnType<typeof claudeTalk>>) => {
    const answered = await asksOnScreen(talk, { questions: QUESTION })
    talk.line('assistant', [{ type: 'tool_use', id: 'toolu_1', name: 'AskUserQuestion', input: { questions: QUESTION } }])
    return { answered, shows: 'Which way?' }
  },
}

for (const [what, ask] of Object.entries(ASKED)) {
  test(`Back sends no key to a ${what}, and leaves as before`, async ({ page }) => {
    const talk = await claudeTalk()
    talk.user('Clean up')
    const { answered, shows } = await ask(talk)
    // Every key that the page asks the daemon to press.
    const keys: string[] = []
    page.on('request', (r) => {
      if (r.method() === 'POST' && /\/chat\//.test(new URL(r.url()).pathname)) keys.push(r.url())
    })
    await enter(page, talk.id)
    await expect(page.locator('[data-asks]')).toContainText(shows, { timeout: 15_000 })
    await page.waitForTimeout(1500) // by now a key would be taken
    // A sheet over the card closes alone.
    await page.getByRole('button', { name: 'Session actions' }).tap()
    await expect(sheet(page)).toBeVisible()
    await back(page)
    await expect(sheet(page)).toHaveCount(0)
    await goesHome(page)
    await page.waitForTimeout(1000)
    expect(keys).toEqual([])
    expect(answered()).toBeUndefined()
    await kill(talk.id)
  })
}

test('after a link from two layers deep, Back shows the page that it names', async ({ page }) => {
  const talk = await start('codex')
  const chat = `/sessions/${talk.id}`
  await enter(page, talk.id)
  await page.getByRole('button', { name: 'Commands', exact: true }).tap()
  await sheet(page).getByRole('button', { name: /^\/mcp/ }).tap()
  await expect(page.getByRole('region', { name: 'MCP servers', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Session actions' }).tap()
  await sheet(page).getByRole('link', { name: 'Overview' }).tap()
  await expect.poll(() => pathOf(page)).toBe('/')
  await back(page)
  await expect.poll(() => pathOf(page)).toBe(chat)
  await expect(page.getByRole('log')).toBeVisible()
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toHaveCount(0)
  // The card is there again, and on top again.
  await expect(page.getByRole('region', { name: 'MCP servers', exact: true })).toBeVisible()
  await back(page)
  await expect(page.getByRole('region', { name: 'MCP servers', exact: true })).toHaveCount(0)
  expect(pathOf(page)).toBe(chat)
  await goesHome(page)
  await kill(talk.id)
})

test('a page that another replaces from inside a layer is gone from the way back', async ({ page }) => {
  const session = await launch('shell', 'to delete')
  await inTerminal(page, session)
  // By the sheet's own Back, on a page that a link led to.
  await authenticate(page)
  await page.goto(`${loadState().baseURL}/sessions/${session.id}`)
  await page.getByRole('button', { name: 'Session actions' }).tap()
  await sheet(page).getByRole('button', { name: 'Back', exact: true }).tap()
  await expect.poll(() => pathOf(page)).toBe('/')
  await page.waitForTimeout(300)
  await page.goBack()
  await page.waitForTimeout(300)
  expect(pathOf(page)).not.toBe(`/sessions/${session.id}`)

  // By deleting the session.
  await kill(session.id)
  await page.goto(`${loadState().baseURL}/sessions/${session.id}`)
  await page.getByRole('button', { name: 'Delete', exact: true }).first().tap()
  await sheet(page).getByRole('button', { name: /^Delete/ }).tap()
  await expect.poll(() => pathOf(page)).toBe('/')
  await page.waitForTimeout(300)
  await page.goBack()
  await page.waitForTimeout(300)
  expect(pathOf(page)).not.toBe(`/sessions/${session.id}`)
})

test('Back closes a dialog over a dialog one by one', async ({ page }) => {
  await authenticate(page)
  await page.getByRole('button', { name: 'New session' }).first().tap()
  const dialog = sheet(page, 'New session')
  await dialog.getByRole('button', { name: 'Browse' }).tap()
  await expect(sheet(page, 'Choose a folder')).toBeVisible()
  await back(page)
  await expect(sheet(page, 'Choose a folder')).toHaveCount(0)
  await expect(dialog).toBeVisible()
  await back(page)
  await expect(sheet(page)).toHaveCount(0)
  expect(pathOf(page)).toBe('/')
})

test.describe('on its side', () => {
  test.use({ viewport: { width: 844, height: 390 } })

  test('choosing Chat closes the sheet with the actions', async ({ page }) => {
    const session = await launch('claude-talk', 'sideways')
    await inTerminal(page, session)
    await enter(page, session.id)
    await page.getByRole('button', { name: 'Session actions' }).tap()
    await sheet(page).getByRole('button', { name: 'Chat', exact: true }).tap()
    await expect(sheet(page)).toHaveCount(0)
    await expect(page.getByRole('log')).toBeVisible()
    await goesHome(page)
    await kill(session.id)
  })
})
