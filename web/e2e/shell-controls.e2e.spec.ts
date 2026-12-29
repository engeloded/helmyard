import { expect, test, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import { claudeTalk, needsPermission } from './chat-talk'
import { inTerminal, kill, launch, loadState } from './helpers'
import { config, makeRun } from './setup'
import { twoServers } from './two-servers'

// Every control of the shell is on the screen and can be hit, on each page, in both views and at each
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
  /** Tasks, the editor and another server: all that the shell can hold. */
  isRich: boolean
  /** The connected server cannot be reached, which every page says. */
  isAway?: boolean
  mode: DisplayMode
  isTouch: boolean
  view: 'full' | 'simple'
}

const SEARCH: Control = ['button', 'Search or start anything']
const BELL: Control = ['button', /^Notifications/]
const THEME: Control = ['button', /^Switch to (light|dark) mode$/]
const NEW: Control = ['button', 'New session']
const NEW_TAB: Control = ['button', 'New tab']
const TAB_BAR: Control[] = ['New tab', 'Split right', 'Split down'].map((name) => ['button', name, 'in the tab bar'])
const SPLIT: Control = ['button', 'Split this view']
const RESUME: Control = ['button', 'Resume a conversation']
const BACK: Control = ['button', 'Back']
const viewButton = (other: 'full' | 'simple'): Control => ['button', `Switch to the ${other} view`]
const only = (isThere: boolean, ...controls: Control[]) => (isThere ? controls : [])

const pagesOf = (isRich: boolean, first = 'Sessions'): Control[] =>
  [first, 'History', ...(isRich ? ['Tasks', 'Editor'] : []), 'Settings'].map((name) => ['link', name])

/** Chrome offers it in a tab, also in full screen, but not in the app's own window. */
const hasInstall = (mode: DisplayMode) => mode !== 'standalone'

/** The sections of the Settings, which may need a scroll. */
const SECTIONS = ['General', 'Agents', 'Projects', 'Notifications', 'Hooks', 'Servers', 'Network', 'Remote access', 'Config file'].map((name): Control => ['link', new RegExp(`^${name}(,|$)`), 'in the page'])

const isSession = (path: string) => path.startsWith('/sessions/')

/** How a page says that a server is away: over a terminal of another one, only in a word. */
const awayNotice = (path: string, { own }: Terminals): Control => (path === own ? ['button', 'my-vm is away', 'in the page'] : ['button', 'Try my-vm again'])

/** What is on the screen of that layout with nothing opened. */
function expected({ isRich, isAway, mode, isTouch, view }: Setup, width: number, path: string): Control[] {
  const back = only(path !== '/', BACK)
  const hasSidebar = view === 'simple' && width >= (isTouch ? 1024 : PHONE_BELOW)
  const tabBar = only((hasSidebar || !isTouch) && width >= PHONE_BELOW, ...TAB_BAR)
  if (hasSidebar && width >= SIDEBAR_OPEN_FROM)
    return [SEARCH, BELL, ['button', 'Collapse the sidebar'], NEW, RESUME, NEW_TAB, SPLIT, ...tabBar, ...pagesOf(isRich, 'Overview'), viewButton('full'), THEME, ['button', 'More']]
  if (hasSidebar) return [['button', 'Open the sidebar'], NEW, SEARCH, BELL, NEW_TAB, SPLIT, ...tabBar, viewButton('full'), ['button', 'More']]

  if (isTouch || width < PHONE_BELOW) {
    // An open session has the whole screen, but for the way out. One of a server that is away does not open.
    if (isSession(path) && !(isAway && path.includes('~'))) return [['button', view === 'simple' ? /^All sessions/ : 'Back', 'in the page']]
    const pages = pagesOf(isRich).filter(([, name]) => name !== 'History')
    return [...back, SEARCH, BELL, ['button', 'More controls'], ...pages, ...only(!isRich, RESUME), NEW]
  }
  return [
    ...back,
    ...pagesOf(isRich),
    ['button', /^Live now, \d+ waiting$/],
    RESUME,
    NEW,
    SEARCH,
    BELL,
    ...tabBar,
    ...only(!isSession(path), SPLIT),
    viewButton('simple'),
    ['button', 'New window'],
    THEME,
    ...only(isRich, ['button', 'Other servers']),
    ['button', 'Log out'],
    ...only(hasInstall(mode), ['button', 'Install app']),
  ]
}

interface Opening {
  opener: Control
  inside: Control[]
}

/** The controls that open the rest, and what is in each. */
function openings({ isRich, mode, isTouch, view }: Setup, width: number): Opening[] {
  const isPhone = isTouch || width < PHONE_BELOW
  if (view === 'simple' && width >= (isTouch ? 1024 : PHONE_BELOW)) {
    const items = [
      ...(width < SIDEBAR_OPEN_FROM ? ['Overview', 'History', ...(isRich ? ['Tasks', 'Editor'] : []), 'Settings', /^Switch to (light|dark) mode$/] : []),
      'New Helmyard window',
      ...(isRich ? ['New editor window', /^Desk/] : []),
      ...(hasInstall(mode) ? ['Install app'] : []),
      'Log out',
    ]
    const menu: Opening = { opener: ['button', 'More'], inside: items.map((name) => ['menuitem', name]) }
    const over: Opening = { opener: ['button', 'Open the sidebar'], inside: [SEARCH, NEW, RESUME, NEW_TAB, SPLIT, ...pagesOf(isRich, 'Overview'), viewButton('full'), THEME, ['button', 'More'], ['button', 'Close']] }
    return width < SIDEBAR_OPEN_FROM ? [menu, over] : [menu]
  }
  if (!isPhone) return []
  const sheet: Opening = {
    opener: ['button', 'More controls'],
    inside: [
      viewButton(view === 'full' ? 'simple' : 'full'),
      THEME,
      ...only(hasInstall(mode), ['button', 'Install app']),
      ...only(isRich, ['link', 'Desk']),
      ...only(width >= PHONE_BELOW, ['button', 'Open in new window']),
      ['button', 'Log out'],
    ],
  }
  return [sheet]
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
  await page.addInitScript((view) => localStorage.setItem('helmyard-view', view), setup.view)
  if (setup.isRich)
    await page.route('**/api/healthz', async (route) => {
      const answer = await route.fetch()
      const more = { tasks: 'jira', editor: { installed: true, running: false }, servers: [{ name: 'Desk', url: 'https://desk.example' }] }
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
      const where = `${setup.view} view, ${setup.mode}, ${setup.isTouch ? 'touch' : 'mouse'}, ${path}, ${width}:`
      wrong.push(...(await troubles(page, [...expected(setup, width, path), ...only(setup.isAway === true, awayNotice(path, terminals))])).map((why) => `${where} ${why}`))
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
  ['full', 'a tab', 'browser', false],
  ['full', 'the app on a touch screen', 'standalone', true],
  ['simple', 'a tab', 'browser', false],
  ['simple', 'the app on a touch screen', 'standalone', true],
] as const

for (const [situation, { isRich, ...rest }] of SITUATIONS) {
  const isAway = 'isAway' in rest
  for (const [view, kind, mode, isTouch] of WINDOWS) {
    test(`every control of the ${view} view can be used at every width in ${kind}, ${situation}`, async ({ browser }) => {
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
        const setup: Setup = { isRich, isAway, mode, isTouch, view }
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

test('the full view has New window in a tab, in the app and in full screen, also after a change of the view', async ({ browser }) => {
  const { baseURL } = loadState()
  const session = await launch('shell', 'one')
  try {
    for (const mode of ['standalone', 'fullscreen', 'browser'] as const) {
      const { context, page } = await openShell(browser, { isRich: true, mode, isTouch: false, view: 'simple' }, {})
      await page.goto(baseURL)
      await page.getByRole('button', { name: 'Switch to the full view' }).click()
      const button = page.getByRole('banner').getByRole('button', { name: 'New window' })
      await button.click()
      await expect(page.getByRole('menuitem')).toHaveText(['Helmyard', 'Editor'])
      const [other] = await Promise.all([context.waitForEvent('page'), page.getByRole('menuitem', { name: 'Helmyard' }).click()])
      await expect(other).toHaveURL(baseURL + '/')
      await page.unrouteAll({ behavior: 'ignoreErrors' })
      await context.close()
    }
  } finally {
    await kill(session.id)
  }
})
