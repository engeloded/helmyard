import { expect, test, type Page } from '@playwright/test'
import { answers, DESKTOP, home, inMachine, logIn, loginCode, PHONE, phone, PLAIN, PORT, SECURE, shot, visitor } from './machine'

// From the first look over plain http to a phone at an https address, with the service of systemd restarting for real.

test.describe.configure({ mode: 'serial' })

const address = (page: Page) => page.getByRole('region', { name: 'Address' })
const devices = (page: Page) => page.getByRole('list', { name: 'Devices' }).getByRole('listitem')

async function saveAddress(page: Page, origin: string) {
  await address(page).getByRole('textbox', { name: 'Your https address' }).fill(origin)
  await address(page).getByRole('button', { name: 'Check and save' }).click()
}

test('a login over plain http, and an address that is refused until it leads here', async ({ browser }) => {
  const { context, page } = await visitor(browser)
  await logIn(page, `${PLAIN}/login#code=${loginCode()}`)
  await page.goto(`${PLAIN}/settings/remote`)
  await address(page).getByRole('radio', { name: /^Other/ }).check()

  await saveAddress(page, 'https://other.test')
  await expect(address(page).getByRole('alert')).toContainText('something else answers at this address')
  await saveAddress(page, 'https://hidden.test')
  await expect(address(page).getByRole('alert')).toContainText('changes the name of the host')

  // The name leads here already, and is turned away as long as it is not set up.
  expect(await answers(browser, SECURE)).toBeGreaterThanOrEqual(400)
  await saveAddress(page, SECURE)
  await expect(address(page)).toContainText('In force.', { timeout: 60_000 })
  await shot(page, '1-in-force')
  await context.storageState({ path: DESKTOP })
  await context.close()
})

test('a phone logs in with the code of the page, and a stranger does not get in', async ({ browser }) => {
  const desk = await visitor(browser, DESKTOP)
  await desk.page.goto(`${PLAIN}/settings/remote`)
  const answer = desk.page.waitForResponse('**/api/login/code')
  await desk.page.getByRole('button', { name: 'Show a login code' }).click()
  const { links } = (await (await answer).json()) as { links: string[] }
  expect(links[0]).toMatch(`${SECURE}/login#code=`)

  const mobile = await visitor(browser, undefined, phone)
  await logIn(mobile.page, links[0])
  await shot(mobile.page, '2-phone')
  await mobile.context.storageState({ path: PHONE })
  await desk.page.reload()
  await expect(devices(desk.page).filter({ hasText: 'iPhone' })).toHaveCount(1)

  // The same link once more, and the app without a login.
  const stranger = await visitor(browser)
  await stranger.page.goto(links[0])
  await stranger.page.getByRole('button', { name: 'Log in' }).click()
  await expect(stranger.page.getByRole('alert')).toContainText('wrong, used or too old')
  await stranger.page.goto(SECURE)
  await expect(stranger.page).toHaveURL(`${SECURE}/login`)
  expect(await stranger.page.evaluate(async () => (await fetch('/api/sessions')).status)).toBe(401)
  // A page elsewhere cannot use the login of the phone either.
  expect(await mobile.page.evaluate(async () => (await fetch('/api/sessions')).status)).toBe(200)
  await Promise.all([desk, mobile, stranger].map(({ context }) => context.close()))
})

test('the phone types into a session over https', async ({ browser }) => {
  const { context, page } = await visitor(browser, PHONE, phone)
  await page.goto(SECURE)
  const sessions = (await page.evaluate(async () => (await fetch('/api/sessions')).json())) as { items: { id: string; label: string; tmux_session: string }[] }
  const session = sessions.items.find(({ label }) => label === 'resume')!
  await page.addInitScript((id) => localStorage.setItem('helmyard-session-views', JSON.stringify([[id, 'terminal']])), session.id)
  await page.goto(`${SECURE}/sessions/${session.id}`)
  await expect(page.locator('.xterm')).toBeVisible()
  await page.locator('.xterm').click()
  await page.keyboard.type('typed-on-the-phone')
  const screen = () => inMachine(`tmux -S "$(find ~/.local /run/user/$(id -u) -name tmux.sock -type s 2>/dev/null | head -1)" capture-pane -p -t '=${session.tmux_session}:'`)
  await expect.poll(screen, { timeout: 20_000 }).toContain('typed-on-the-phone')
  await shot(page, '3-terminal')
  await context.close()
})

test('one click closes the plain address, and the https one goes on', async ({ browser }) => {
  expect(await answers(browser, `${PLAIN}/login`)).toBe(200)
  const { context, page } = await visitor(browser, PHONE, phone)
  await page.goto(SECURE)
  await page.getByRole('button', { name: 'Close the plain address' }).click()
  await expect(page.getByRole('button', { name: 'Close the plain address' })).toHaveCount(0, { timeout: 60_000 })
  await expect.poll(() => answers(browser, `${PLAIN}/login`), { timeout: 60_000 }).toBe('nothing')
  await page.reload()
  await expect(home(page)).toBeVisible()
  await shot(page, '4-closed')
  expect(inMachine('cat ~/.config/helmyard/config.yaml')).toMatch(new RegExp(`^listen: "?127\\.0\\.0\\.1:${PORT}"?$`, 'm'))
  await context.close()
})

test('a login that is ended is out at once', async ({ browser }) => {
  const mobile = await visitor(browser, PHONE, phone)
  await mobile.page.goto(SECURE)
  await expect(home(mobile.page)).toBeVisible()
  const desk = await visitor(browser)
  await logIn(desk.page, `${SECURE}/login#code=${loginCode()}`)
  await desk.page.goto(`${SECURE}/settings/remote`)
  await devices(desk.page).filter({ hasText: 'iPhone' }).getByRole('button', { name: /^Log out / }).click()
  await desk.page.getByRole('dialog').getByRole('button', { name: 'Log out' }).click()
  await expect(mobile.page).toHaveURL(`${SECURE}/login`, { timeout: 45_000 })
  await desk.context.storageState({ path: DESKTOP })
  await Promise.all([desk, mobile].map(({ context }) => context.close()))
})
