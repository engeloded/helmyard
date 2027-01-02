import { execFileSync } from 'node:child_process'
import { devices, expect, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'

/** The machine of test/vm/run.sh, as its user and as a browser elsewhere sees it. */

const folder = process.env.SESSIONBAY_VM!
export const PORT = process.env.SESSIONBAY_VM_PORT!
/** Plain http at the machine's own address in its network. */
export const PLAIN = `http://10.0.2.15:${PORT}`
export const SECURE = 'https://sessionbay.test'

export const DESKTOP = `${folder}/desktop.json`
export const PHONE = `${folder}/phone.json`
export const phone: BrowserContextOptions = { ...devices['iPhone 13'], deviceScaleFactor: 1 }

/** Runs a command in the machine, as the user of SessionBay. */
export function inMachine(command: string, input = ''): string {
  const quoted = `'${command.replaceAll("'", `'\\''`)}'`
  return execFileSync('ssh', ['-F', `${folder}/ssh_config`, 'vm', `sudo -iu tester sh -c ${quoted}`], { input, encoding: 'utf8', timeout: 60_000 })
}

export const loginCode = () => (JSON.parse(inMachine('sessionbay login --json')) as { code: string }).code

export const home = (page: Page) => page.getByRole('heading', { level: 1, name: 'Overview' })

export async function logIn(page: Page, link: string) {
  await page.goto(link)
  await page.getByRole('button', { name: 'Log in' }).click()
  await expect(home(page)).toBeVisible()
}

export async function visitor(browser: Browser, state?: string, more: BrowserContextOptions = {}) {
  const context = await browser.newContext({ ...more, storageState: state ?? { cookies: [], origins: [] } })
  return { context, page: await context.newPage() }
}

export async function shot(page: Page, name: string) {
  if (process.env.SHOTS) await page.screenshot({ path: `${process.env.SHOTS}/vm-${name}.png`, fullPage: true })
}

/** What an address answers to a page that is not there: the status, or that nothing does. */
export async function answers(browser: Browser, url: string, state?: string): Promise<number | 'nothing'> {
  const { context, page } = await visitor(browser, state)
  try {
    return (await page.goto(url, { timeout: 5000 }))!.status()
  } catch {
    return 'nothing'
  } finally {
    await context.close()
  }
}
