import { expect, test, type Page } from '@playwright/test'
import { agentSizes, expectWholeScreen, launchFakeAgent } from './agent-terminal'
import { claudeTalk, log, needsPermission, PHONE, sessionURL, waits } from './chat-talk'
import { openSessionList, authenticate, daemonApi, inTerminal, kill, launch, loadState } from './helpers'
import { expectFocused, panes, pick } from './tabs'

// The workspace against a private daemon: the desktop sidebar and the phone's full session list.

const list = (page: Page) => page.getByRole('navigation', { name: 'Sessions' })
const row = (page: Page, id: string) => list(page).locator(`a[data-item="${id}"]`)
const group = (page: Page, name: string) => list(page).getByRole('region', { name, exact: true })
const named = (id: string, label: string) => daemonApi().patch(`/sessions/${id}`, { label })

const started: string[] = []
const keep = <T extends { id: string }>(session: T) => {
  started.push(session.id)
  return session
}
test.afterEach(async () => {
  await Promise.all(started.splice(0).map(kill))
})

test.describe('on a desktop', () => {
  test.use({ viewport: { width: 1440, height: 900 } })

  test('@small the desktop sidebar ignores a previously saved Full view and preserves a draft', async ({ page }) => {
    await page.addInitScript(() => localStorage.setItem('sessionbay-view', 'full'))
    const talk = keep(await claudeTalk())
    await named(talk.id, 'the open one')
    talk.user('hello')
    talk.agent('hello to you')
    await page.goto(sessionURL(talk.id))
    await page.getByRole('button', { name: 'Chat', exact: true }).click()
    await expect(log(page).getByText('hello to you')).toBeVisible()
    const box = page.locator('[data-chat-box] textarea')
    await box.fill('not sent yet')
    await box.evaluate((el) => el.setAttribute('data-same', ''))

    await page.getByRole('button', { name: 'Collapse the sidebar' }).click()
    await expect(row(page, talk.id)).toHaveAttribute('aria-current', 'page')
    await expect(page.getByRole('banner')).toHaveCount(0)
    await expect(page.locator('[data-same]')).toHaveValue('not sent yet')
    await page.reload()
    await expect(row(page, talk.id)).toBeVisible()
    await expect(page.getByRole('button', { name: /^Switch to the (full|simple) view$/ })).toHaveCount(0)
    await expect(box).toHaveValue('not sent yet')
  })

  test('what waits moves to the top, and back when it is answered', async ({ page }) => {
    const [talk, done] = [keep(await claudeTalk()), keep(await claudeTalk())]
    await page.goto(loadState().baseURL + '/history')
    await expect(row(page, talk.id)).toBeVisible()
    needsPermission(talk, 'May it run make?')
    waits(done, 'message', 'All done')
    await expect(group(page, 'Needs you').locator(`[data-item="${talk.id}"]`)).toContainText('May it run make?')
    await expect(group(page, 'Finished').locator(`[data-item="${done.id}"]`)).toBeVisible()
    await expect(page.locator('[data-wait-news]')).toHaveText(/needs you|has finished/)
    await row(page, talk.id).click()
    await expect(page).toHaveURL(new RegExp(`/sessions/${talk.id}\\?view=chat|/sessions/${talk.id}$`))
    await expect(row(page, talk.id)).toHaveAttribute('aria-current', 'page')
  })

  test('the keys go from the session to the list and back', async ({ page }) => {
    const [first, second] = [keep(await claudeTalk()), keep(await claudeTalk())]
    await page.goto(sessionURL(first.id))
    await expect(row(page, second.id)).toBeVisible()
    await page.locator('body').press('F6')
    await expect(row(page, first.id)).toBeFocused()
    await page.keyboard.press('ArrowDown')
    await page.keyboard.press('ArrowUp')
    await expect(row(page, first.id)).toBeFocused()
    await page.keyboard.press('ArrowRight')
    await page.keyboard.press('Enter')
    await expect(page.getByRole('menuitem', { name: 'End session' })).toBeVisible()
    await page.keyboard.press('Escape')
    await row(page, first.id).click({ button: 'right' })
    await expect(page.getByRole('menuitem', { name: 'End session' })).toBeVisible()
    await page.keyboard.press('Escape')
    await row(page, first.id).focus()
    await page.keyboard.press('Escape')
    await expect.poll(() => page.evaluate(() => Boolean(document.activeElement?.closest('main')))).toBe(true)
  })

  test('collapsing gives a terminal its new size once', async ({ page }) => {
    const agent = keep(await launchFakeAgent())
    await inTerminal(page, agent)
    await page.goto(sessionURL(agent.id))
    const before = await expectWholeScreen(page)
    const sizes = agentSizes(agent).length
    await page.getByRole('button', { name: 'Collapse the sidebar' }).click()
    await expect.poll(() => agentSizes(agent).length).toBeGreaterThan(sizes)
    const after = await expectWholeScreen(page)
    expect(Number(after.grid.split('x')[0])).toBeGreaterThan(Number(before.grid.split('x')[0]))
    expect(agentSizes(agent)).toHaveLength(sizes + 1)
  })

  test('the panels go by the room beside the sidebar', async ({ page }) => {
    const talk = keep(await claudeTalk())
    await page.goto(sessionURL(talk.id))
    const aside = page.getByRole('complementary', { name: 'Files and timeline' })
    await page.getByRole('button', { name: /^Git/ }).click()
    await expect(aside).toBeVisible()
    await page.setViewportSize({ width: 1100, height: 800 })
    await expect(aside).toHaveCount(0)
    await expect(list(page)).toBeVisible()
    await page.setViewportSize({ width: 900, height: 800 })
    await page.getByRole('button', { name: 'Open the sidebar' }).click()
    const over = page.getByRole('dialog', { name: 'Sidebar' })
    await over.getByRole('link', { name: 'History' }).click()
    await expect(over).toHaveCount(0)
    await expect(page).toHaveURL(/\/history$/)
  })

  test('History stays reachable in the short desktop sidebar and overlay', async ({ page }) => {
    const { baseURL } = await authenticate(page)
    await page.setViewportSize({ width: 1024, height: 320 })
    const sidebar = page.getByRole('complementary', { name: 'Sidebar' })
    await expect(sidebar.getByRole('link', { name: 'Terminated', exact: true })).toHaveCount(0)
    await sidebar.getByRole('link', { name: 'History', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'History', exact: true })).toBeVisible()
    await page.goto(baseURL + '/')
    await page.setViewportSize({ width: 900, height: 240 })
    await sidebar.getByRole('button', { name: 'Open the sidebar' }).click()
    const sheet = page.getByRole('dialog', { name: 'Sidebar' })
    await expect(sheet.getByRole('link', { name: 'Terminated', exact: true })).toHaveCount(0)
    await sheet.getByRole('link', { name: 'History', exact: true }).click()
    await expect(sheet).toHaveCount(0)
    await expect(page).toHaveURL(/\/history$/)
    await page.getByRole('tab', { name: 'Ended', exact: true }).click()
    await expect(page.getByRole('heading', { name: 'Terminated sessions' })).toBeVisible()
  })

  test('a sidebar over the page closes with one Escape, also while a tip shows', async ({ page }) => {
    await page.setViewportSize({ width: 900, height: 800 })
    const talk = keep(await claudeTalk())
    await page.goto(sessionURL(talk.id))
    const button = page.getByRole('button', { name: 'Open the sidebar' })
    const over = page.getByRole('dialog', { name: 'Sidebar' })
    await button.focus()
    await page.keyboard.press('Enter')
    await expect(over).toBeVisible()
    await over.getByRole('button', { name: 'Search or start anything' }).focus()
    await expect(page.getByRole('tooltip', { name: /^Search or start anything/ })).toBeVisible()
    await page.keyboard.press('Escape')
    await expect(over).toHaveCount(0)
    await expect(button).toBeFocused()
    // The same from a row of the list.
    await page.keyboard.press('Enter')
    await over.locator(`a[data-item="${talk.id}"]`).focus()
    await page.keyboard.press('Escape')
    await expect(over).toHaveCount(0)
    await expect(button).toBeFocused()
  })

  test('the row of the open session is in view after a reload, and a name with a space is found', async ({ page }) => {
    const sessions = []
    for (let i = 0; i < 14; i++) sessions.push(keep(await launch('shell', `row number ${String.fromCharCode(97 + i)}`)))
    await page.setViewportSize({ width: 1440, height: 500 })
    const last = sessions[13].id
    await page.goto(sessionURL(last))
    await expect(row(page, last)).toBeInViewport({ ratio: 1 })
    // Shells stay in one section. An agent changes it while it settles, which can push the open one out of view.
    await expect(group(page, 'Live').locator('a[data-item]')).toHaveCount(14)
    await page.reload()
    await expect(row(page, last)).toBeInViewport({ ratio: 1 })
    await page.locator('body').press('F6')
    await expect(row(page, last)).toBeFocused()
    await page.keyboard.type('row number d')
    await expect(row(page, sessions[3].id)).toBeFocused()
    await page.getByRole('button', { name: 'Collapse the sidebar' }).click()
    await expect(page.getByRole('button', { name: 'Open the sidebar' })).toBeVisible()
    await expect(row(page, last)).toBeInViewport({ ratio: 1 })
    await page.reload()
    await expect(row(page, last)).toBeInViewport({ ratio: 1 })
  })

  test('General settings no longer offer a workspace layout choice', async ({ page }) => {
    const { baseURL } = await authenticate(page)
    await page.goto(baseURL + '/settings/general')
    await expect(page.getByRole('complementary', { name: 'Sidebar' })).toBeVisible()
    await expect(page.getByRole('radio', { name: /^(Full|Simple)/ })).toHaveCount(0)
  })
})

test.describe('on a wide touchscreen', () => {
  test.use({ viewport: { width: 1100, height: 540 }, hasTouch: true, isMobile: true })

  test('@small a sidebar row allows a native swipe and anchors its hold menu', async ({ page }) => {
    for (let i = 0; i < 9; i++) keep(await launch('shell', `sidebar touch ${i}`))
    await authenticate(page)
    const roster = page.locator('[data-sidebar] [data-session-list]')
    const links = roster.locator('a[data-item]')
    await expect(links).toHaveCount(9)
    await expect(links.filter({ hasText: 'starting' })).toHaveCount(0)
    const touch = await page.context().newCDPSession(page)
    const pointOf = async (link: typeof links) => {
      const box = (await link.boundingBox())!
      return { x: Math.round(box.x + 40), y: Math.round(box.y + box.height / 2) }
    }
    const start = (point: { x: number; y: number }) =>
      touch.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: [point] })
    const end = () => touch.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
    const menu = page.getByRole('menu')
    try {
      const swipeRow = links.nth(2)
      await expect(swipeRow).toBeInViewport()
      const point = await pointOf(swipeRow)
      await start(point)
      for (const distance of [25, 65, 100]) {
        await touch.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: [{ ...point, y: point.y - distance }] })
      }
      await expect.poll(() => roster.evaluate((el) => el.scrollTop)).toBeGreaterThan(0)
      await end()
      await page.clock.install()
      await page.clock.runFor(600)
      await expect(menu).toHaveCount(0)
      await expect(page).toHaveURL(loadState().baseURL + '/')

      // The roster can reorder as the fixture sessions settle.
      const ref = await links.last().getAttribute('data-item')
      const link = roster.locator(`a[data-item="${ref}"]`)
      // It does not retry by itself when the row moves to another group just then.
      await expect(() => link.scrollIntoViewIfNeeded()).toPass()
      const trigger = link.locator('..').locator('[data-row-menu]')
      await expect(trigger).toBeVisible()
      const anchor = (await trigger.boundingBox())!
      await start(await pointOf(link))
      await page.clock.runFor(600)
      await expect(menu.getByRole('menuitem', { name: 'End session' })).toBeVisible()
      const popup = (await menu.boundingBox())!
      expect(Math.abs(popup.x + popup.width - (anchor.x + anchor.width))).toBeLessThan(8)
      await end()
      await expect(menu).toBeVisible()
      await expect(page).toHaveURL(loadState().baseURL + '/')
      await page.keyboard.press('Escape')
      await expect(trigger).toBeFocused()

      const heldName = await link.getAttribute('data-name')
      const paneName = heldName === 'sidebar touch 0' ? 'sidebar touch 1' : 'sidebar touch 0'
      await page.keyboard.press('Alt+Shift+KeyD')
      await pick(page, paneName)
      await expect(panes(page)).toHaveCount(2)
      await expectFocused(page, paneName)
      await expect(() => link.scrollIntoViewIfNeeded()).toPass()
      await start(await pointOf(link))
      await page.clock.runFor(600)
      await expect(menu).toBeVisible()
      // If the browser sends a compatibility click to the original link, it reaches
      // the workspace's document listener before React's row handler.
      await link.dispatchEvent('click', { button: 0, detail: 1 })
      await end()
      await page.clock.runFor(300)
      await expectFocused(page, paneName)
      await expect(menu).toBeVisible()
    } finally {
      await touch.detach()
    }
  })
})

/** Scrolls from the top until a title is pinned, and says how far its words are from those of the title it took over from. */
const takeover = (page: Page) => list(page).evaluate(async (el) => {
  const frame = () => new Promise((done) => requestAnimationFrame(() => requestAnimationFrame(done)))
  for (el.scrollTop = 0; el.scrollTop < el.scrollHeight - el.clientHeight; el.scrollTop += 1) {
    await frame()
    const pinned = el.querySelector('[data-pinned-title]')
    if (!pinned) continue
    const name = pinned.getAttribute('aria-label')!.replace('Minimize ', '')
    const words = (button: Element) => [...button.querySelectorAll(':scope > span')].map((span) => span.getBoundingClientRect())
    const [own, count] = words(el.querySelector(`section[aria-label="${name}"] > h2 > button`)!)
    const [title, number] = words(pinned)
    return [title.x - own.x, title.y - own.y, number.right - count.right]
  }
  return null
})

test.describe('the title of a long list', () => {
  test.use({ viewport: { width: 1280, height: 720 } })

  test('stays at the top once it has scrolled away, and folds from there', async ({ page }) => {
    const sessions = []
    for (let i = 0; i < 14; i++) sessions.push(keep(await launch('claude', `long ${i}`)))
    await authenticate(page)
    const pinned = page.locator('[data-pinned-title]')
    await expect(row(page, sessions[13].id)).toBeAttached()
    await expect(pinned).toHaveCount(0)
    for (const off of (await takeover(page))!) expect(Math.abs(off)).toBeLessThanOrEqual(1.5)
    await list(page).evaluate((el) => (el.scrollTop = el.scrollHeight))
    await expect(pinned).toBeVisible()
    const title = (await pinned.getAttribute('aria-label'))!.replace('Minimize ', '')
    const [at, box] = [(await pinned.boundingBox())!, (await list(page).boundingBox())!]
    expect(Math.abs(at.y - box.y)).toBeLessThan(2)
    // The wheel scrolls from on the title too, as it is part of the list.
    const scrolled = () => list(page).evaluate((el) => el.scrollTop)
    const end = await scrolled()
    await pinned.hover()
    await page.mouse.wheel(0, -60)
    await expect.poll(scrolled).toBeLessThan(end)
    await pinned.click()
    await expect(group(page, title).getByRole('button', { name: new RegExp(`^${title}`) })).toHaveAttribute('aria-expanded', 'false')
    await expect(group(page, title).getByRole('button', { name: new RegExp(`^${title}`) })).toBeInViewport()
    await expect(pinned).toHaveCount(0)
  })
})

// A click aimed at a button while its dialog opens has to find it there.
test('a dialog opens where it stays', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 900 })
  const session = keep(await launch('claude', 'still dialog'))
  await authenticate(page)
  const travel = async (role: 'dialog', open: () => Promise<void>) => {
    await page.evaluate((role) => {
      const seen: [number, number][] = []
      Object.assign(window, { seen })
      const look = () => {
        const box = document.querySelector(`[role="${role}"]`)?.getBoundingClientRect()
        if (box) seen.push([box.x + box.width / 2, box.y + box.height / 2])
        if (seen.length < 30) requestAnimationFrame(look)
      }
      look()
    }, role)
    await open()
    await page.waitForFunction(() => (window as unknown as { seen: unknown[] }).seen.length >= 30)
    const seen = await page.evaluate(() => (window as unknown as { seen: [number, number][] }).seen)
    const [x, y] = seen.at(-1)!
    return Math.max(...seen.map(([a, b]) => Math.hypot(a - x, b - y)))
  }
  expect(await travel('dialog', () => page.getByRole('button', { name: 'New session', exact: true }).first().click())).toBeLessThan(10)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await row(page, session.id).click({ button: 'right' })
  expect(await travel('dialog', () => page.getByRole('menuitem', { name: 'End session' }).click())).toBeLessThan(10)
})

test.describe('on a phone', () => {
  test.use(PHONE)

  test('a long list has its title at the top, high enough for a thumb', async ({ page }) => {
    const sessions = []
    for (let i = 0; i < 14; i++) sessions.push(keep(await launch('claude', `thumb ${i}`)))
    await authenticate(page)
    await page.locator('[data-phone-sessions]').tap()
    await expect(row(page, sessions[13].id)).toBeAttached()
    // The drawer slides in, and new sessions still move between Live and Idle: until both have settled
    // the title can move or leave under the thumb.
    const pinned = page.locator('[data-pinned-title]')
    await expect(async () => {
      for (const off of (await takeover(page))!) expect(Math.abs(off)).toBeLessThanOrEqual(1.5)
      await list(page).evaluate((el) => (el.scrollTop = el.scrollHeight))
      expect((await pinned.boundingBox())!.height).toBeGreaterThanOrEqual(44)
      const title = (await pinned.getAttribute('aria-label'))!.replace('Minimize ', '')
      await pinned.tap({ timeout: 1000 })
      await expect(group(page, title).getByRole('button', { name: new RegExp(`^${title}`) })).toHaveAttribute('aria-expanded', 'false', { timeout: 1000 })
    }).toPass()
  })

  test('@small the phone Overview can fold a group and a session leads back to its place in Sessions', async ({ page }) => {
    const sessions = []
    for (let i = 0; i < 12; i++) sessions.push(keep(await launch('claude', `phone ${i}`)))
    const talk = keep(await claudeTalk())
    needsPermission(talk)
    await authenticate(page)
    const needs = page.getByRole('region', { name: 'Needs you now', exact: true })
    const toggle = needs.getByRole('button', { name: 'Needs you now', exact: true })
    const wait = needs.locator(`[data-session="${talk.id}"]`).getByRole('link')
    await expect(toggle).toHaveAttribute('aria-expanded', 'true')
    await expect(wait).toBeVisible()
    await toggle.tap()
    await expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await expect(needs.getByText('1', { exact: true })).toBeVisible()
    await expect(wait).toHaveCount(0)
    await openSessionList(page)
    await expect(group(page, 'Needs you').locator(`[data-item="${talk.id}"]`)).toBeVisible()
    const last = row(page, sessions[11].id)
    await last.scrollIntoViewIfNeeded()
    const place = await page.locator('#main-content').evaluate((el) => el.scrollTop)
    expect(place).toBeGreaterThan(0)
    await last.tap()
    await expect(page).toHaveURL(new RegExp(sessions[11].id))
    await page.getByRole('button', { name: /^All sessions, \d+ waiting$/ }).tap()
    await expect(last).toBeInViewport()
    expect(await page.locator('#main-content').evaluate((el) => el.scrollTop)).toBe(place)

    // One that waits opens in Chat, which its address asks for only at first.
    const entries = () => page.evaluate(() => (window as unknown as { navigation: { currentEntry: { index: number } } }).navigation.currentEntry.index)
    const home = await entries()
    await row(page, talk.id).tap()
    await expect(page.getByRole('button', { name: 'Chat', exact: true })).toHaveAttribute('aria-pressed', 'true')
    await expect(page).toHaveURL(new RegExp(`/sessions/${talk.id}$`))
    await page.getByRole('button', { name: /^All sessions/ }).tap()
    await expect(row(page, talk.id)).toBeVisible()
    expect(await entries()).toBe(home)

    await page.goBack()
    await expect(page.getByRole('heading', { name: 'Overview', level: 1 })).toBeVisible()

    // An alert opens a session with nothing before it.
    await page.goto(sessionURL(talk.id))
    await page.getByRole('button', { name: /^All sessions/ }).tap()
    await expect(row(page, talk.id)).toBeVisible()
  })
})
