import * as fs from 'node:fs'
import * as path from 'node:path'
import { test, expect, type BrowserContext, type Locator, type Page } from '@playwright/test'
import { claudeTalk, endsTurn, needsPermission, waits } from './chat-talk'
import { startDaemon, stopDaemon } from './daemon'
import { openSessionList, daemonApi, kill, launch, layersInHistory, showTerminal, tmux } from './helpers'
import { fixtureSSHFingerprint, fixtureSSHPassword, twoServers } from './two-servers'

// Two real daemons. Only ssh is a stand-in, which starts the bridge with the folders of the other one.

test('the Ended history tab retains the Sessions server filter', async ({ browser }) => {
  const { hub, teardown } = await twoServers(() => launch('shell', 'local live'))
  try {
    const remote = await launch('shell', 'remote live')
    const ended = await launch('shell', 'remote terminated')
    await kill(ended.id)
    await expect.poll(() => daemonApi().get(`/sessions/${ended.id}`)).toMatchObject({ session: { state: 'dead' } })
    for (const isPhone of [false, true]) {
      const context = await browser.newContext({
        storageState: hub.storage, isMobile: isPhone, hasTouch: isPhone,
        viewport: isPhone ? { width: 390, height: 800 } : { width: 1440, height: 900 },
      })
      try {
        const page = await context.newPage()
        await page.goto(hub.state.baseURL)
        const main = page.getByRole('main')
        const servers = main.getByRole('group', { name: 'Servers' })
        await servers.getByRole('button', { name: 'my-vm' }).click()
        // The list of that one server has an address of its own, and its history is asked for the same one.
        await expect(page).toHaveURL(/\?server=[a-z0-9]{6}$/)
        await page.goto(`${hub.state.baseURL}/sessions${new URL(page.url()).search}`)
        await expect(main.locator(`[data-session$="~${remote.id}"]`)).toBeVisible()
        await main.getByRole('link', { name: 'Session history' }).click()
        await main.getByRole('tab', { name: 'Ended', exact: true }).click()
        await expect(page).toHaveURL(/\/history\?show=ended&server=[a-z0-9]{6}$/)
        await expect(main.getByRole('combobox', { name: 'Server' }).locator('option:checked')).toHaveText('my-vm')
        await expect(main.locator(`[data-session$="~${ended.id}"]`)).toBeVisible()
        await expect(main.locator(`[data-session$="~${remote.id}"]`)).toHaveCount(0)
        await main.getByRole('link', { name: 'Active sessions' }).click()
        await expect(main.locator(`[data-session$="~${remote.id}"]`)).toBeVisible()
        await expect(main.getByText('local live', { exact: true })).toHaveCount(0)
      } finally {
        await context.close()
      }
    }
  } finally {
    await teardown()
  }
})

test('the sessions of a connected server are in the list, and one of them works through it', async ({ browser }) => {
  test.setTimeout(120_000)
  const { hub, there, teardown } = await twoServers()
  try {
    // This run was made last, so the helpers ask its daemon.
    const session = await launch('shell', 'far away')

    for (const phone of [false, true]) {
      const context = await browser.newContext(phone ? { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true, storageState: hub.storage } : { storageState: hub.storage })
      const page = await context.newPage()
      const asked: string[] = []
      page.on('request', (request) => asked.push(new URL(request.url()).origin))
      await page.goto(hub.state.baseURL)
      await openSessionList(page)
      const main = page.getByRole('main')
      const row = main.locator(`[data-session$="~${session.id}"]`)
      const sessionLink = row.getByRole('link', { name: /far away/ })
      await expect(sessionLink).toBeVisible()
      await expect(row.getByText('my-vm', { exact: true })).toBeVisible()
      await page.screenshot({ path: test.info().outputPath(`home-${phone ? 'phone' : 'desktop'}.png`), fullPage: true })
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)

      // The list of a phone has one button with a menu, the page a button for each.
      const chips = main.getByRole('group', { name: 'Servers', exact: true }).getByRole('button')
      if (phone) await chooseServer(main, 1)
      else await chips.nth(1).click()
      await expect(row).toBeHidden()
      if (phone) await chooseServer(main, /my-vm/)
      else await chips.filter({ hasText: 'my-vm' }).click()
      if (!phone) await expect(page).toHaveURL(/\?server=[a-z0-9]{6}$/)
      await layersInHistory(page, 0)
      await page.reload()
      await sessionLink.click()

      await expect(page).toHaveURL(new RegExp(`/sessions/[a-z0-9]{6}~${session.id}`))
      await showTerminal(page)
      await page.locator('[data-terminal]').first().click()
      const file = path.join(there.state.work, `typed-${phone}`)
      await page.keyboard.type(`touch '${file}'`)
      await page.keyboard.press('Enter')
      await expect.poll(() => fs.existsSync(file)).toBe(true)
      await page.screenshot({ path: test.info().outputPath(`session-${phone ? 'phone' : 'desktop'}.png`) })

      // A new one there, in a folder of that machine.
      await page.goto(hub.state.baseURL)
      await page.getByRole('button', { name: 'New session' }).filter({ visible: true }).first().click()
      const dialog = page.getByRole('dialog')
      await dialog.getByLabel('Server').selectOption('my-vm')
      await dialog.getByRole('button', { name: 'Shell', exact: true }).click()
      await dialog.getByLabel('Folder', { exact: true }).fill(there.state.work)
      await dialog.getByLabel('Name').fill(`started from the hub ${phone}`)
      await page.screenshot({ path: test.info().outputPath(`new-${phone ? 'phone' : 'desktop'}.png`) })
      await dialog.getByRole('button', { name: 'Open shell' }).click()
      await expect(page).toHaveURL(/\/sessions\/[a-z0-9]{6}~/)
      await expect(page.getByText(`started from the hub ${phone}`).filter({ visible: true }).first()).toBeVisible()

      await page.goto(`${hub.state.baseURL}/history`)
      await page.getByRole('combobox', { name: 'Server' }).selectOption('my-vm')
      await expect(page.getByRole('link', { name: `Open session started from the hub ${phone}` })).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
      await page.screenshot({ path: test.info().outputPath(`history-${phone ? 'phone' : 'desktop'}.png`) })
      // The browser talks to the main server alone.
      expect(new Set(asked)).toEqual(new Set([hub.state.baseURL]))
      await context.close()
    }
  } finally {
    await teardown()
  }
})

test('the session list shows them beside its own, by name and by filter', async ({ browser }) => {
  test.setTimeout(120_000)
  const { hub, there, teardown } = await twoServers(() => launch('shell', 'near by'))
  try {
    const session = await launch('shell', 'far away')

    for (const [size, viewport] of Object.entries({ desktop: { width: 1440, height: 900 }, narrow: { width: 900, height: 800 }, phone: { width: 390, height: 800 } })) {
      const isPhone = size === 'phone'
      const context = await browser.newContext({ viewport, isMobile: isPhone, hasTouch: isPhone, storageState: hub.storage })
      const page = await context.newPage()
      const picture = (name: string) => page.screenshot({ path: test.info().outputPath(`simple-${name}-${size}.png`) })
      await page.goto(hub.state.baseURL + (isPhone ? '/sessions' : ''))
      if (size === 'narrow') await page.getByRole('button', { name: 'Open the sidebar' }).click()
      const list = page.getByRole('navigation', { name: 'Sessions' }).filter({ visible: true }).last()
      const [near, far] = ['near by', 'far away'].map((name) => list.locator(`[data-name="${name}"]`))
      await expect(far).toContainText('on my-vm')
      await expect(near).toContainText(/on (?!my-vm)\S+/)
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
      await picture('all')

      await chooseServer(page, /my-vm/)
      await expect(near).toBeHidden()
      await expect(far).toBeVisible()
      await chooseServer(page, 1)
      await expect(far).toBeHidden()
      await expect(near).toBeVisible()
      await chooseServer(page, /All servers/)

      await far.click()
      await expect(page).toHaveURL(new RegExp(`/sessions/[a-z0-9]{6}~${session.id}`))
      await showTerminal(page)
      await expect(page.locator('[data-server]').filter({ visible: true }).first()).toContainText('my-vm')
      await picture('session')
      await context.close()
    }

    // The other server goes away: what ran there stays in sight, and nothing else is lost.
    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, storageState: hub.storage })
    const page = await context.newPage()
    await page.goto(hub.state.baseURL)
    const far = page.locator('[data-session-list] [data-name="far away"]')
    await expect(far).toBeVisible()
    // Overview says why only where that server is the chosen one.
    const chip = page.getByRole('main').getByRole('group', { name: 'Servers' }).getByRole('button', { name: /my-vm/ })
    await stopDaemon(there.state)
    await chip.click()
    await expect(page.getByText(/my-vm is (offline|not connected)/)).toBeVisible({ timeout: 40_000 })
    await expect(far).toBeVisible()
    await expect(page.getByRole('button', { name: 'Try my-vm again' })).toBeVisible()
    await page.screenshot({ path: test.info().outputPath('simple-away-desktop.png') })
    await context.close()
  } finally {
    await teardown()
  }
})

test('the bell has the questions of a connected server, also those from while the main one was off, each once', async ({ browser }) => {
  test.setTimeout(120_000)
  const { hub, teardown } = await twoServers()
  try {
    const first = await claudeTalk()
    const context = await browser.newContext({ storageState: hub.storage })
    const page = await context.newPage()
    await page.goto(hub.state.baseURL + '/sessions')
    const firstRow = page.getByRole('main').locator(`[data-session$="~${first.id}"]`)
    await expect(firstRow.getByText('my-vm', { exact: true })).toBeVisible()
    // The link is new, and what waited before it would not count as unread.
    await page.waitForTimeout(4_000)
    needsPermission(first, 'May I delete the first build?')
    await expect(page.getByRole('button', { name: 'Notifications (1 unread)' }).filter({ visible: true }).first()).toBeVisible({ timeout: 20_000 })

    const second = await claudeTalk()
    await stopDaemon(hub.state)
    needsPermission(second, 'May I delete the second build?')
    await page.waitForTimeout(3_000)
    await startDaemon(hub.state, new URL(hub.state.apiURL).host)
    for (const phone of [false, true]) {
      const again = await browser.newContext(phone ? { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true, storageState: hub.storage } : { storageState: hub.storage })
      const view = await again.newPage()
      await view.goto(hub.state.baseURL + '/sessions')
      const secondRow = view.getByRole('main').locator(`[data-session$="~${second.id}"]`)
      await expect(secondRow.getByText('my-vm', { exact: true })).toBeVisible({ timeout: 20_000 })
      await view.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
      // The test logs in anew after the restart, which the bell has as well.
      const items = view.getByRole('list', { name: 'Notification history' }).getByRole('listitem').filter({ hasText: 'May I delete' })
      await expect(items).toHaveCount(2)
      await expect(items.first()).toContainText('the second build')
      await expect(items.first()).toContainText('my-vm')
      await view.waitForTimeout(500) // the sheet slides in
      await view.screenshot({ path: test.info().outputPath(`bell-${phone ? 'phone' : 'desktop'}.png`) })
      await items.first().getByRole('link').click()
      await expect(view).toHaveURL(new RegExp(`/sessions/[a-z0-9]{6}~${second.id}`))
      await again.close()
    }
    await context.close()
  } finally {
    await teardown()
  }
})

test('the Settings list the server with its state and can remove it', async ({ browser }) => {
  test.setTimeout(120_000)
  const { hub, there, teardown } = await twoServers()
  try {
    const session = await launch('shell', 'ended there')
    await daemonApi().post(`/sessions/${session.id}/kill`)
    for (const phone of [false, true]) {
      const context = await browser.newContext(phone ? { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true, storageState: hub.storage } : { storageState: hub.storage })
      const page = await context.newPage()
      const picture = (name: string) => page.screenshot({ path: test.info().outputPath(`${name}-${phone ? 'phone' : 'desktop'}.png`), fullPage: true })
      await page.goto(hub.state.baseURL)
      const recent = page.getByRole('region', { name: 'Recent work' })
      await expect(recent.getByRole('link', { name: 'Open session ended there' })).toBeVisible()
      await expect(recent).toContainText('my-vm')
      await picture('recent')

      await page.goto(`${hub.state.baseURL}/settings/servers`)
      const list = page.getByRole('region', { name: 'Connected servers' })
      await expect(list.getByRole('listitem')).toContainText('Connected')
      const add = page.getByRole('button', { name: 'Add server' })
      await expect(add).toBeVisible()
      await expect(page.getByRole('button', { name: 'Add link' })).toHaveCount(0)
      await picture('settings')
      await add.click()
      const form = page.getByRole('dialog', { name: 'Add server' })
      await expect(form.getByLabel('SSH address')).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
      await picture('settings-add')
      await form.getByRole('button', { name: 'Cancel' }).click()
      await expect(form).toHaveCount(0)

      // One of another version is only looked at. The daemons here are the same program, so the answer is made up.
      await page.route('**/api/servers', async (route) => {
        const answer = await route.fetch()
        const said = await answer.json()
        await route.fulfill({ response: answer, json: { ...said, items: said.items.map((one: object) => ({ ...one, version: '0.1.0', update: 'there' })) } })
      })
      await layersInHistory(page, 0)
      await page.reload()
      await expect(list.getByRole('button', { name: 'Look for an update of my-vm…' })).toBeVisible()
      await picture('settings-old')
      await page.unroute('**/api/servers')
      await context.close()
    }

    const context = await browser.newContext({ storageState: hub.storage })
    const page = await context.newPage()
    await stopDaemon(there.state)
    await page.goto(`${hub.state.baseURL}/settings/servers`)
    await expect(page.getByRole('region', { name: 'Connected servers' })).toContainText('Offline', { timeout: 40_000 })
    await page.screenshot({ path: test.info().outputPath('settings-away.png') })
    await page.getByRole('button', { name: 'Remove my-vm' }).click()
    await page.getByRole('dialog').getByRole('button', { name: 'Remove' }).click()
    await expect(page.getByText(/^No servers yet/)).toBeVisible()
    for (const [name, width, height] of [['desktop', 1440, 900], ['phone', 390, 800]] as const) {
      await page.setViewportSize({ width, height })
      await page.screenshot({ path: test.info().outputPath(`settings-none-${name}.png`), fullPage: true })
    }
    await context.close()
  } finally {
    await teardown()
  }
})

test('Settings enrolls an SSH server with a one-time password and opens its session', async ({ browser }) => {
  const { hub, there, teardown } = await twoServers(undefined, false, true)
  try {
    const far = await launch('shell', 'browser-enrolled shell')
    const context = await browser.newContext({ viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true, storageState: hub.storage })
    const page = await context.newPage()
    const keys = path.join(there.state.home, '.ssh/authorized_keys')
    await page.goto(`${hub.state.baseURL}/settings/servers`)
    const list = page.getByRole('region', { name: 'Connected servers' })
    await expect(list).toContainText('No servers yet')
    await list.getByRole('button', { name: 'Add server' }).click()
    const form = page.getByRole('dialog', { name: 'Add server' })
    await form.getByLabel('SSH address').fill('me@box')
    await form.getByLabel('Display name').fill('my-vm')
    await form.getByRole('button', { name: 'Connect over SSH' }).click()
    await expect(form.getByText(fixtureSSHFingerprint, { exact: false })).toBeVisible()
    await form.getByRole('button', { name: 'Trust host key' }).click()
    await expect(form.getByText('Use the test account password.', { exact: false })).toBeVisible()
    await form.getByLabel('SSH response').fill(fixtureSSHPassword)
    await form.getByRole('button', { name: 'Continue' }).click()
    await expect(form.getByText(keys)).toBeVisible()
    await expect(form.getByText(/sessionbay-peer/)).toBeVisible()
    expect(fs.existsSync(keys)).toBe(false)
    await form.getByRole('button', { name: 'Install key and add server' }).click()
    await expect(form).toBeHidden()
    await expect(list.getByRole('listitem')).toContainText('Connected')
    expect(fs.readFileSync(keys, 'utf8')).toContain('sessionbay-peer ')
    await page.goto(hub.state.baseURL)
    await openSessionList(page)
    const row = page.getByRole('main').locator(`[data-session$="~${far.id}"]`)
    const session = row.getByRole('link', { name: /browser-enrolled shell/ })
    await expect(session).toBeVisible()
    await expect(row.getByText('my-vm', { exact: true })).toBeVisible()
    await session.click()
    await expect(page).toHaveURL(new RegExp(`/sessions/[a-z0-9]{6}~${far.id}`))
    await context.close()
  } finally {
    await teardown()
  }
})

test('Settings can use an SSH alias and existing credentials without installing a key', async ({ browser }) => {
  const { hub, there, teardown } = await twoServers(undefined, false)
  try {
    const context = await browser.newContext({ storageState: hub.storage })
    const page = await context.newPage()
    const keys = path.join(there.state.home, '.ssh/authorized_keys')
    await page.goto(`${hub.state.baseURL}/settings/servers`)
    const list = page.getByRole('region', { name: 'Connected servers' })
    await list.getByRole('button', { name: 'Add server' }).click()
    const form = page.getByRole('dialog', { name: 'Add server' })
    await form.getByLabel('SSH address').fill('box')
    await form.getByLabel('Display name').fill('my-vm')
    await form.getByLabel('Use existing SSH setup').check()
    await form.getByRole('button', { name: 'Connect over SSH' }).click()
    await expect(form.getByText(/use the hub’s existing SSH setup/)).toBeVisible()
    await form.getByRole('button', { name: 'Add connection' }).click()
    await expect(list.getByRole('listitem')).toContainText('Connected')
    expect(fs.existsSync(keys)).toBe(false)
    await context.close()
  } finally {
    await teardown()
  }
})

test('a finished turn of a connected server is seen there once its page is looked at here', async ({ browser }) => {
  test.setTimeout(120_000)
  const { hub, there, teardown } = await twoServers()
  try {
    const talk = await claudeTalk()
    endsTurn(talk, 'All done')
    talk.status('idle')
    waits(talk, 'message', 'All done')
    const stands = async () => {
      const list = await daemonApi().get<{ sessions: { id: string; activity?: string }[]; needs_you: unknown[] }>('/sessions/derived')
      return `${list.sessions.find((s) => s.id === talk.id)?.activity} ${list.needs_you.length}`
    }
    await expect.poll(stands).toBe('finished 1')

    const context = await browser.newContext({ viewport: { width: 1440, height: 900 }, storageState: hub.storage })
    const page = await context.newPage()
    await page.goto(hub.state.baseURL)
    const far = page.locator('[data-session-list]').getByRole('region', { name: 'Finished' }).locator('a[data-item]')
    await expect(far).toHaveCount(1)
    const ref = await far.getAttribute('data-item')
    await far.click()
    await expect(page).toHaveURL(new RegExp(`/sessions/[a-z0-9]{6}~${talk.id}`))
    await expect.poll(stands).toBe('idle 0')
    const idle = page.locator(`[data-session-list] a[data-item="${ref}"]`)
    await page.mouse.move(900, 500)
    const unread = page.getByRole('menuitem', { name: 'Mark unread' })
    await expect(async () => {
      await idle.click({ button: 'right', timeout: 1000 })
      if (!await unread.isVisible()) await page.keyboard.press('Escape')
      await expect(unread).toBeVisible({ timeout: 300 })
    }).toPass({ timeout: 10_000 })
    await unread.click()
    await page.mouse.move(900, 500)
    await expect.poll(stands).toBe('finished 1')
    await expect(far).toHaveCount(1)
    await context.close()
    expect(there.state.work).not.toBe(hub.state.work)
  } finally {
    await teardown()
  }
})

test('a server behind a VPN that goes off is said to be away where it matters, and comes back by itself with all that happened', async ({ browser }) => {
  test.setTimeout(240_000)
  let atHome = ''
  const { hub, teardown, vpn } = await twoServers(async () => { atHome = (await launch('shell', 'at home')).id })
  try {
    const shell = await launch('shell', 'far away')
    const talk = await claudeTalk()
    const contexts: BrowserContext[] = []
    const open = async (phone: boolean, at: string) => {
      const context = await browser.newContext(phone ? { viewport: { width: 390, height: 800 }, isMobile: true, hasTouch: true, storageState: hub.storage } : { storageState: hub.storage })
      contexts.push(context)
      const page = await context.newPage()
      await page.goto(hub.state.baseURL + at)
      return page
    }
    const home = await open(false, '/sessions')
    await expect(home.locator('main [data-session] [data-server]').filter({ hasText: 'my-vm' })).toHaveCount(2)
    const key = (await (await home.request.get(`${hub.state.baseURL}/api/servers`)).json()).items[0].key as string
    const terminal = await open(false, `/sessions/${key}~${shell.id}`)
    await showTerminal(terminal)
    const chat = await open(true, `/sessions/${key}~${talk.id}`)
    const box = chat.getByRole('textbox', { name: 'Message' })
    await box.fill('typed before the VPN went off')
    const small = await open(true, `/sessions/${key}~${shell.id}`)
    await showTerminal(small)
    const list = await open(true, '/sessions')
    await chooseServer(list.getByRole('main'), /my-vm/)
    // A terminal of the main server has nothing to do with it.
    const own = await open(false, `/sessions/${atHome}`)
    await showTerminal(own)
    const pages = { terminal, small, chat, list }
    await home.waitForTimeout(4_000) // the hub knows what waited before

    // No terminal changes its size, which would paint the agent anew.
    const size = () => Promise.all([terminal, small, own].map((page) => page.locator('.terminal-shell').boundingBox()))
    const before = await size()
    vpn.off()
    const began = Date.now()
    needsPermission(talk, 'May I delete the build?')
    for (const [name, page] of Object.entries(pages)) {
      const line = awayOn(page)
      await expect(line).toContainText('my-vm is offline', { timeout: 45_000 })
      if (name === 'terminal') expect(Date.now() - began).toBeLessThan(30_000)
      await expect(line).toContainText('if it needs a VPN, is that on?', { timeout: 20_000 })
      await expect(line.getByRole('button', { name: 'Try my-vm again' })).toBeVisible()
      expect(await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth)).toBeLessThanOrEqual(0)
      await page.screenshot({ path: test.info().outputPath(`vpn-off-${name}.png`) })
    }
    // A page that has nothing to do with that server says nothing. Its list marks the button of the filter.
    await expect(awayOn(own)).toHaveCount(0)
    // Neither does Overview for all servers. It does for that one.
    await expect(awayOn(home)).toHaveCount(0)
    await own.getByRole('button', { name: /^Filter: .*offline/ }).click()
    // The menu stays open to show what comes of it.
    await own.getByRole('menuitem', { name: 'Try my-vm again' }).click()
    await expect(own.getByRole('menuitem', { name: /^Try(ing)? my-vm/ })).toBeVisible()
    await own.screenshot({ path: test.info().outputPath('vpn-off-filter.png') })
    await own.keyboard.press('Escape')
    await expect(home.getByRole('link', { name: 'Open session far away' })).toBeVisible()
    await expect(home.getByText('(offline)').first()).toBeVisible()
    // Nothing claims to know how they stand.
    await expect(home.getByText('One is open. Two are out of reach.')).toBeVisible()
    await expect(home.locator('main [data-session]').getByText('not known')).toHaveCount(2)
    const chips = home.getByRole('main').getByRole('group', { name: 'Servers' })
    await chips.getByRole('button', { name: /my-vm/ }).click()
    await expect(awayOn(home)).toContainText('my-vm is offline')
    await chips.getByRole('button', { name: 'All', exact: true }).click()
    await expect(awayOn(home)).toHaveCount(0)
    await expect(terminal.getByText('running', { exact: true })).toHaveCount(0)
    const refused = await home.evaluate(async (key) => {
      const began = Date.now()
      const answer = await fetch(`/api/servers/${key}/api/sessions`)
      return { status: answer.status, took: Date.now() - began }
    }, key)
    expect(refused.status).toBe(503)
    expect(refused.took).toBeLessThan(1_000)
    await expect(box).toHaveValue('typed before the VPN went off')

    expect(await size()).toEqual(before)
    const again = awayOn(pages.list).getByRole('button', { name: 'Try my-vm again' })
    await again.click()
    await expect(again).toHaveText('Trying…')
    await expect(again).toHaveText('Try again', { timeout: 15_000 })
    vpn.on() // and nobody clicks
    for (const page of Object.values(pages)) await expect(awayOn(page)).toBeHidden({ timeout: 30_000 })
    await expect(own.getByRole('button', { name: /^Filter: .*offline/ })).toHaveCount(0)
    expect(await size()).toEqual(before)
    await expect(box).toHaveValue('typed before the VPN went off')
    // The terminal that was open all the time takes input again.
    await terminal.locator('[data-terminal] textarea').first().focus()
    await expect(async () => {
      await terminal.keyboard.type('echo back-$((40+2))\n')
      expect(tmux('capture-pane', '-p', '-t', shell.tmux_session)).toContain('back-42')
    }).toPass({ timeout: 30_000 })
    await expect(home.getByRole('button', { name: 'Notifications (1 unread)' }).filter({ visible: true }).first()).toBeVisible({ timeout: 20_000 })
    await home.waitForTimeout(3_000)
    await home.getByRole('button', { name: /^Notifications/ }).filter({ visible: true }).first().click()
    // The login of the test is there as well.
    await expect(home.getByRole('list', { name: 'Notification history' }).getByRole('listitem').filter({ hasText: 'May I delete' })).toHaveCount(1)
    await Promise.all(contexts.map((context) => context.close()))
  } finally {
    await teardown()
  }
})

/** Chooses in the menu of the list's filter, by name or by place. */
async function chooseServer(within: Page | Locator, which: RegExp | number) {
  await within.getByRole('button', { name: /^Filter: / }).filter({ visible: true }).last().click()
  const page = 'goto' in within ? within : within.page()
  const rows = page.getByRole('menuitemradio')
  await (typeof which === 'number' ? rows.nth(which) : rows.filter({ hasText: which })).click()
}

const awayOn = (page: Page) => page.getByRole('region', { name: 'Servers that are away' })
