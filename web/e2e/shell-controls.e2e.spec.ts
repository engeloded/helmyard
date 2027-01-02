import { expect, test, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import { claudeTalk, needsPermission } from './chat-talk'
import { inTerminal, kill, launch, loadState } from './helpers'
import { config, makeRun } from './setup'
import { twoServers } from './two-servers'

// Every control of the shell is on the screen and can be hit, on each page, at each
// width. What must be there is written out for each layout, so that one that gets lost fails here.
// A control that is new in the shell belongs in these lists.

// Those of usual windows, and the narrowest at which the dock and the header say more.
const WIDTHS = [1920, 1536, 1440, 1280, 1100, 1024, 900, 880, 768, 390]
/** As many problems tell enough, and waiting for each to settle takes time. */
const MOST_PROBLEMS = 12
const PHONE_BELOW = 768
const SIDEBAR_OPEN_FROM = 1024

/** A role and accessible name, with a region when the shell has another control of the same name. */
type Control = [role: 'button' | 'link' | 'menuitem', name: string | RegExp, place?: 'in the page' | 'in the tab bar']
type DisplayMode = 'browser' | 'standalone' | 'fullscreen'

/** The pages of sessions that show their terminal: of this server, and of the connected one. */
interface Terminals {
  own: string
  far?: string
}

interface Setup {
  /** Tasks and the editor are available. */
  isRich: boolean
  /** The connected server cannot be reached. */
  isAway?: boolean
  mode: DisplayMode
  isTouch: boolean
}

const SEARCH: Control = ['button', 'Search or start anything']
const BELL: Control = ['button', /^Notifications/]
const THEME: Control = ['button', /^Switch to (light|dark) mode$/]
const NEW: Control = ['button', 'New session']
const TAB_BAR: Control = ['button', 'New tab', 'in the tab bar']
const NEW_WINDOW: Control = ['button', 'New window']
const SPLIT: Control = ['button', 'Split this view']
const RESUME: Control = ['button', 'Resume a conversation']
const BACK: Control = ['button', 'Back']
const only = (isThere: boolean, ...controls: Control[]) => (isThere ? controls : [])

const pagesOf = (isRich: boolean, first = 'Overview'): Control[] =>
  [first, 'History', ...(isRich ? ['Tasks', 'Editor'] : []), 'Settings'].map((name) => ['link', name])

/** Chrome offers it in a tab, also in full screen, but not in the app's own window. */
const hasInstall = (mode: DisplayMode) => mode !== 'standalone'

/** The sections of the Settings, which may need a scroll. */
const SECTIONS = ['General', 'Agents', 'Projects', 'Notifications', 'Servers', 'Network', 'Remote access', 'Config file'].map((name): Control => ['link', new RegExp(`^${name}(,|$)`), 'in the page'])

const isSession = (path: string) => path.startsWith('/sessions/')

/** Where a page says that the connected server is away and offers to try again: only where that server
 *  is in question, which is a session of it. Overview says so only when that server is chosen there. */
const awayNotice = (path: string, { far }: Terminals): Control[] => only(path === far, ['button', 'Try my-vm again', 'in the page'])

/** On every page the list's filter or the rail says so besides. */
const AWAY_FILTER: Control = ['button', /^Filter: .*a server is offline$/]
const AWAY_RAIL: Control = ['button', 'Cannot be reached: my-vm']

/** What is on the screen of that layout with nothing opened. */
function expected({ isRich, isAway, isTouch }: Setup, width: number, path: string): Control[] {
  const back = only(path !== '/', BACK)
  const hasSidebar = width >= (isTouch ? 1024 : PHONE_BELOW)
  const tabBar = only((hasSidebar || !isTouch) && width >= PHONE_BELOW, TAB_BAR)
  if (hasSidebar && width >= SIDEBAR_OPEN_FROM)
    return [SEARCH, BELL, ['button', 'Collapse the sidebar'], NEW, RESUME, NEW_WINDOW, SPLIT, ...tabBar, ...pagesOf(isRich, 'Overview'), THEME, ['button', 'More'], ...only(!!isAway, AWAY_FILTER)]
  if (hasSidebar) return [['button', 'Open the sidebar'], NEW, SEARCH, BELL, SPLIT, ...tabBar, ['button', 'More'], ...only(!!isAway, AWAY_RAIL)]

  // An open session has the whole screen, but for the way out. One of a server that is away does not open.
  if (isSession(path) && !(isAway && path.includes('~'))) return [['button', 'Back', 'in the page'], ['button', /^All sessions/, 'in the page']]
  const pages = pagesOf(isRich).filter(([, name]) => name !== 'History')
  return [...back, ['button', 'Sessions'], SEARCH, BELL, ['button', 'More controls'], ...pages, ...only(!isRich, RESUME), NEW]
}

interface Opening {
  opener: Control
  inside: Control[]
}

/** The controls that open the rest, and what is in each. */
function openings({ isRich, isAway, mode, isTouch }: Setup, width: number): Opening[] {
  const isPhone = isTouch || width < PHONE_BELOW
  if (width >= (isTouch ? 1024 : PHONE_BELOW)) {
    const items = [
      ...(width < SIDEBAR_OPEN_FROM ? ['Overview', 'History', ...(isRich ? ['Tasks', 'Editor'] : []), 'Settings', /^Switch to (light|dark) mode$/] : []),
      'New SessionBay window',
      ...(isRich ? ['New editor window'] : []),
      ...(hasInstall(mode) ? ['Install app'] : []),
      'Log out',
    ]
    const menu: Opening = { opener: ['button', 'More'], inside: items.map((name) => ['menuitem', name]) }
    const over: Opening = { opener: ['button', 'Open the sidebar'], inside: [SEARCH, NEW, RESUME, NEW_WINDOW, SPLIT, ...pagesOf(isRich, 'Overview'), THEME, ['button', 'More'], ['button', 'Close'], ...only(!!isAway, AWAY_FILTER)] }
    return width < SIDEBAR_OPEN_FROM ? [menu, over] : [menu]
  }
  if (!isPhone) return []
  const sheet: Opening = {
    opener: ['button', 'More controls'],
    inside: [
      THEME,
      ...only(hasInstall(mode), ['button', 'Install app']),
      ...only(width >= PHONE_BELOW, ['button', 'Open in new window']),
      ['button', 'Log out'],
    ],
  }
  return [sheet, { opener: ['button', 'Sessions'], inside: [['button', 'New session'], ['button', 'Close'], ...only(!!isAway, AWAY_FILTER)] }]
}

/** Why a control cannot be used, '' if it can. */
async function trouble(page: Page, [role, name, place]: Control, isScrolled = false): Promise<string> {
  const all = page.getByRole(role, typeof name === 'string' ? { name, exact: true } : { name }).filter({ visible: true })
  const found = await all.evaluateAll((elements, { scroll, place }) => {
    const region = (element: Element) => {
      if (element.closest('main')) return 'in the page'
      if (element.closest('[data-tab-bar]')) return 'in the tab bar'
      return undefined
    }
    return elements.filter((el) => region(el) === place).map((el) => {
      if (scroll) el.scrollIntoView({ block: 'center' })
      const box = el.getBoundingClientRect()
      if (box.left < 0 || box.top < 0 || box.right > innerWidth || box.bottom > innerHeight)
        return `is outside of the window: ${Math.round(box.left)} to ${Math.round(box.right)}, ${Math.round(box.top)} to ${Math.round(box.bottom)}`
      // Its middle and near both ends, where a neighbour covers it first.
      for (const part of [0.5, 0.15, 0.85]) {
        const hit = document.elementFromPoint(box.left + box.width * part, box.top + box.height / 2)
        if (!hit || !el.contains(hit)) return `is covered at ${part * 100}% by ${hit?.outerHTML.slice(0, 90) ?? 'nothing'}`
      }
      return ''
    })
  }, { scroll: isScrolled, place })
  if (found.length === 0) return 'is missing'
  return found.includes('') ? '' : found[0]
}

/** What is wrong with these controls once the page had the time to settle. */
async function troubles(page: Page, controls: Control[], isScrolled = false): Promise<string[]> {
  const until = Date.now() + 4_000
  for (;;) {
    // One look takes a while, and the page may settle within it: the last begins after that time.
    const isLast = Date.now() > until
    const found: string[] = []
    for (const control of controls) {
      const why = await trouble(page, control, isScrolled)
      if (why) found.push(`${control[1]} ${why}`)
    }
    if (found.length === 0 || isLast) return found
    await page.waitForTimeout(100)
  }
}

/** Has the page believe that it is in a window of that kind: a test has only tabs. */
const inDisplayMode = (page: Page, mode: DisplayMode) =>
  page.addInitScript((is) => {
    const real = window.matchMedia.bind(window)
    window.matchMedia = (query) => real(query.replace(/\(display-mode: ([a-z-]+)\)/g, (_, asked) => (asked === is ? '(min-width: 0px)' : '(max-width: 0px)')))
  }, mode)

async function openShell(browser: Browser, setup: Setup, options: BrowserContextOptions) {
  const context = await browser.newContext({ serviceWorkers: 'block', hasTouch: setup.isTouch, isMobile: setup.isTouch, ...options })
  const page = await context.newPage()
  await inDisplayMode(page, setup.mode)
  if (setup.isRich)
    await page.route('**/api/healthz', async (route) => {
      const answer = await route.fetch()
      const more = { tasks: 'jira', editor: { installed: true, running: false } }
      await route.fulfill({ json: { ...((await answer.json()) as object), ...more } })
    })
  return { context, page }
}

async function visit(page: Page, url: string, { mode }: Setup) {
  await page.goto(url)
  await expect(page.locator('#main-content')).toBeVisible()
  // As Chrome does where the app can be installed.
  if (hasInstall(mode)) await page.evaluate(() => window.dispatchEvent(new Event('beforeinstallprompt')))
}

/** Looks at every page at every width, and tells what is wrong. */
async function look(browser: Browser, options: BrowserContextOptions, baseURL: string, setup: Setup, chat: string, terminals: Terminals) {
  const { context, page } = await openShell(browser, setup, options)
  const shown = [terminals.own, terminals.far].filter((path) => path !== undefined)
  await inTerminal(page, ...shown.map((path) => ({ id: path.replace('/sessions/', '') })))
  const wrong: string[] = []
  const paths = ['/', chat, ...shown, '/history', '/settings', '/settings/remote', ...(setup.isRich ? ['/tasks', '/editor'] : [])]
  for (const path of paths) {
    await visit(page, baseURL + path, setup)
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: 900 })
      const where = `${setup.mode}, ${setup.isTouch ? 'touch' : 'mouse'}, ${path}, ${width}:`
      wrong.push(...(await troubles(page, [...expected(setup, width, path), ...(setup.isAway ? awayNotice(path, terminals) : [])])).map((why) => `${where} ${why}`))
      if (path === '/settings') wrong.push(...(await troubles(page, SECTIONS, true)).map((why) => `${where} ${why}`))
      if (setup.isTouch && (await page.getByRole('banner').getByRole('button', { name: 'New window' }).count()) > 0) wrong.push(`${where} New window is in the header`)
      for (const { opener, inside } of path === '/' ? openings(setup, width) : []) {
        const button = page.getByRole(opener[0], { name: opener[1], exact: true })
        if (!(await button.isVisible())) continue // told above
        await button.click()
        wrong.push(...(await troubles(page, inside, true)).map((why) => `${where} in ${opener[1]}, ${why}`))
        await page.keyboard.press('Escape')
        await expect(page.locator('[role=menu], [role=dialog]')).toHaveCount(0)
      }
      if (wrong.length >= MOST_PROBLEMS) break
    }
    if (wrong.length >= MOST_PROBLEMS) break
  }
  await page.unrouteAll({ behavior: 'ignoreErrors' })
  await context.close()
  return wrong
}

/** A terminal that was open when its server went away stays, with the notice over it, which covers none
 *  of the controls. The function that it returns looks. */
async function openBefore(browser: Browser, options: BrowserContextOptions, baseURL: string, setup: Setup, path: string) {
  const { context, page } = await openShell(browser, setup, options)
  await inTerminal(page, { id: path.replace('/sessions/', '') })
  await visit(page, baseURL + path, setup)
  await expect(page.locator('.xterm')).toBeVisible()
  return async () => {
    const wrong: string[] = []
    const notice: Control = ['button', 'Try my-vm again', 'in the page']
    await expect(page.getByRole('button', { name: 'Try my-vm again' })).toBeVisible({ timeout: 45_000 })
    for (const width of WIDTHS) {
      await page.setViewportSize({ width, height: 900 })
      wrong.push(...(await troubles(page, [...expected({ ...setup, isAway: false }, width, path), notice])).map((why) => `open before, ${width}: ${why}`))
      if (wrong.length >= MOST_PROBLEMS) break
    }
    await page.unrouteAll({ behavior: 'ignoreErrors' })
    await context.close()
    return wrong
  }
}

const SITUATIONS = [
  ['on a server alone', { isRich: false }],
  ['with a connected server and every page', { isRich: true }],
  ['while the connected server is away', { isRich: true, isAway: true }],
] as const

// A tab has Install app besides, and nothing else differs in the app's own window.
const WINDOWS = [
  ['a tab', 'browser', false],
  ['the app on a touch screen', 'standalone', true],
] as const

for (const [situation, { isRich, ...rest }] of SITUATIONS) {
  const isAway = 'isAway' in rest
  for (const [kind, mode, isTouch] of WINDOWS) {
    test(`every workspace control can be used at every width in ${kind}, ${situation}`, async ({ browser }) => {
      test.setTimeout(300_000)
      let chat = ''
      const terminals: Terminals = { own: '' }
      const start = async () => {
        const talk = await claudeTalk()
        needsPermission(talk) // the dock is at its widest while something waits
        chat = `/sessions/${talk.id}`
        terminals.own = `/sessions/${(await launch('shell', 'a terminal with quite a long name')).id}`
      }
      const alone = async () => {
        const run = await makeRun(() => config())
        try {
          await start()
        } catch (error) {
          await run.teardown()
          throw error
        }
        return { hub: run, teardown: run.teardown, vpn: undefined }
      }
      const { hub, teardown, vpn } = isRich ? await twoServers(start) : await alone()
      try {
        const setup: Setup = { isRich, isAway, mode, isTouch }
        const options = { storageState: hub.storage }
        const wrong: string[] = []
        if (isRich) {
          const far = await launch('shell', 'far away')
          const context = await browser.newContext({ storageState: hub.storage })
          const states = async () => ((await (await context.request.get(`${hub.state.baseURL}/api/servers`)).json()) as { items: { key: string; state: string }[] }).items
          await expect.poll(async () => (await states())[0].state, { timeout: 30_000 }).toBe('online')
          terminals.far = `/sessions/${(await states())[0].key}~${far.id}`
          if (isAway) {
            const lookAtOpen = await openBefore(browser, options, hub.state.baseURL, setup, terminals.far)
            vpn?.off()
            await expect.poll(async () => (await states())[0].state, { timeout: 45_000 }).toBe('offline')
            wrong.push(...(await lookAtOpen()))
          }
          await context.close()
        }
        wrong.push(...(await look(browser, options, hub.state.baseURL, setup, chat, terminals)))
        expect(wrong).toEqual([])
      } finally {
        await teardown()
      }
    })
  }
}

test('the sidebar can open another window in a tab, the app and full screen', async ({ browser }) => {
  const { baseURL } = loadState()
  const session = await launch('shell', 'one')
  try {
    for (const mode of ['standalone', 'fullscreen', 'browser'] as const) {
      const { context, page } = await openShell(browser, { isRich: true, mode, isTouch: false }, {})
      await page.goto(baseURL)
      await page.getByRole('complementary', { name: 'Sidebar' }).getByRole('button', { name: 'More', exact: true }).click()
      await expect(page.getByRole('menuitem', { name: 'New editor window' })).toBeVisible()
      const [other] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'New SessionBay window' }).click()])
      await expect(other).toHaveURL(baseURL + '/')
      await page.unrouteAll({ behavior: 'ignoreErrors' })
      await context.close()
    }
  } finally {
    await kill(session.id)
  }
})
