import { devices, expect, test, webkit, type Browser, type BrowserContextOptions, type Page } from '@playwright/test'
import * as fs from 'fs'
import * as path from 'path'
import { agentInput, launchFakeAgent, launchMouseShell, openViewer, rigTmux, type AgentSession } from './agent-terminal'
import { OWN_VIEW, waitForTerminal } from './terminal-view'
import { daemonApi, loadState, showTerminal } from './helpers'

// Photos into a session: each one is stored on the host and its path is pasted, never sent.

const DESKTOP = { viewport: { width: 1440, height: 900 }, permissions: ['clipboard-read', 'clipboard-write'] }
const PHONE = { ...devices['iPhone 13'], defaultBrowserType: undefined, deviceScaleFactor: 1 }

const PNG = Buffer.from('iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg==', 'base64')
const picture = (name: string, mimeType = 'image/png', buffer = PNG) => ({ name, mimeType, buffer })

const pages: Page[] = []
async function open(browser: Browser, session: AgentSession, options: BrowserContextOptions = DESKTOP) {
  const page = await openViewer(browser, session, options)
  pages.push(page)
  await waitForTerminal(page)
  return page
}
test.afterEach(async () => {
  await Promise.all(pages.splice(0).map((page) => page.context().close()))
})

const status = (page: Page) => page.getByRole('status').filter({ hasText: /\S/ })
const picker = (page: Page) => page.locator('input[type=file]')

/** The files whose paths were pasted, each as a paste of its own and nothing else around them. */
async function pastedPhotos(session: AgentSession, count: number): Promise<string[]> {
  const pattern = /\x1b\[200~(\/\S+) \x1b\[201~/g
  await expect.poll(() => [...agentInput(session).keys.matchAll(pattern)].length).toBe(count)
  const { keys } = agentInput(session)
  expect(keys.replace(pattern, '')).toBe('')
  return [...keys.matchAll(pattern)].map((match) => match[1])
}

/** Drops or pastes files as the browser does. */
function give(page: Page, type: 'drop' | 'paste', files: { name: string; mimeType: string }[], text = '', target = '.xterm-helper-textarea') {
  return page.evaluate(({ type, files, text, target, png }) => {
    const data = new DataTransfer()
    const bytes = Uint8Array.from(atob(png), (char) => char.charCodeAt(0))
    for (const { name, mimeType } of files) data.items.add(new File([bytes], name, { type: mimeType }))
    if (text) data.setData('text/plain', text)
    const init = { bubbles: true, cancelable: true }
    const event = type === 'drop' ? new DragEvent(type, { ...init, dataTransfer: data }) : new ClipboardEvent(type, { ...init, clipboardData: data })
    document.querySelector(target)!.dispatchEvent(event)
    return event.defaultPrevented
  }, { type, files, text, target, png: PNG.toString('base64') })
}

test.describe('on a computer', () => {
  test('a screenshot is pasted with the keys, the right click and the button', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    await page.evaluate(async (png) => {
      const bytes = Uint8Array.from(atob(png), (char) => char.charCodeAt(0))
      await navigator.clipboard.write([new ClipboardItem({ 'image/png': new Blob([bytes], { type: 'image/png' }) })])
    }, PNG.toString('base64'))
    const screen = page.locator('.xterm-screen')
    await page.evaluate(() => (window as any).__sessionbayXterm.focus())
    const gestures = [
      () => page.keyboard.press('Control+v'),
      async () => {
        await screen.click({ button: 'right' })
        if (OWN_VIEW) await page.getByRole('menuitem', { name: 'Paste' }).click()
      },
      () => page.getByRole('button', { name: 'Paste into the terminal' }).click(),
    ]
    for (const [i, gesture] of gestures.entries()) {
      await gesture()
      await pastedPhotos(session, i + 1)
    }
    await expect(status(page)).toContainText('Photo added')
    const photos = await pastedPhotos(session, 3)
    expect(new Set(photos).size).toBe(3)
    for (const photo of photos) {
      expect(path.dirname(photo)).toBe(path.join(loadState().env.SESSIONBAY_DATA_DIR, 'photos'))
      expect(fs.readFileSync(photo).subarray(1, 4).toString()).toBe('PNG')
      expect(fs.statSync(photo).mode & 0o777).toBe(0o600)
    }
    expect(fs.statSync(path.dirname(photos[0])).mode & 0o777).toBe(0o700)
  })

  test('pictures dropped on the terminal arrive in order, and other files are explained', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    expect(await give(page, 'drop', [{ name: 'a.png', mimeType: 'image/png' }, { name: 'b.png', mimeType: 'image/png' }])).toBe(true)
    await expect(status(page)).toContainText('2 photos added')
    await pastedPhotos(session, 2)
    for (const type of ['drop', 'paste'] as const) {
      expect(await give(page, type, [{ name: 'a.pdf', mimeType: 'application/pdf' }])).toBe(true)
      await expect(status(page)).toContainText('Only text and photos')
      await page.getByRole('button', { name: 'Dismiss' }).click()
    }
    await pastedPhotos(session, 2)
  })

  test('a drop beside the terminal still counts, and elsewhere it does not leave the page', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    const files = [{ name: 'a.png', mimeType: 'image/png' }]
    for (const target of ['[data-sidebar]', 'body', 'main']) expect(await give(page, 'drop', files, '', target)).toBe(true)
    expect(await give(page, 'drop', files, '', '[data-terminal] button')).toBe(true)
    await expect(status(page)).toContainText('Photo added')
    await pastedPhotos(session, 1)
  })

  test('a file copied on a Mac, which comes with its name, is a picture', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    await give(page, 'paste', [{ name: 'a.png', mimeType: 'image/png' }], 'a.png')
    await pastedPhotos(session, 1)
  })

  test('a photo that fails after the user left tells so on the page they are on', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    let fail!: () => void
    const held = new Promise<void>((resolve) => (fail = resolve))
    await page.route('**/terminal/photos', async (route) => {
      await held
      await route.fulfill({ status: 500, json: { error: 'The photo could not be stored.' } })
    })
    await give(page, 'paste', [{ name: 'a.png', mimeType: 'image/png' }])
    await expect(status(page)).toContainText('Uploading photo…')
    const name = (await page.title()).split(' — ')[0].split(' · ')[0]
    await page.getByRole('link', { name: 'Overview' }).first().click()
    await expect(page.locator('.xterm-screen')).toHaveCount(0)
    fail()
    const toast = page.getByRole('listitem').filter({ hasText: 'Photo for' })
    await expect(toast).toContainText('The photo was not added. The photo could not be stored.')
    await expect(toast).toContainText(name)
  })

  test('a copied table, which comes with a picture of itself, stays text', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session)
    await give(page, 'paste', [{ name: 'table.png', mimeType: 'image/png' }], 'a\tb')
    await expect.poll(() => agentInput(session).keys).toBe('\x1b[200~a\tb\x1b[201~')
  })

  test('a photo reaches its own session after the user went to another one', async ({ browser }) => {
    const session = await launchFakeAgent()
    const other = await launchFakeAgent()
    const page = await open(browser, session)
    let release!: () => void
    const held = new Promise<void>((resolve) => (release = resolve))
    await page.route('**/terminal/photos', async (route) => {
      await held
      await route.continue()
    })
    await give(page, 'paste', [{ name: 'a.png', mimeType: 'image/png' }])
    await expect(status(page)).toContainText('Uploading photo…')
    await page.getByRole('link', { name: 'Overview' }).first().click()
    await page.locator(`a[href="/sessions/${other.id}"]`).first().click()
    await showTerminal(page)
    release()
    await pastedPhotos(session, 1)
    expect(agentInput(other).keys).toBe('')
  })

  test('a scrolled-up shell gets the path at its prompt and does not run it', async ({ browser }) => {
    const session = await launchMouseShell()
    rigTmux(session, 'send-keys', '-t', session.tmuxName, 'clear; seq 200', 'Enter')
    const page = await open(browser, session)
    rigTmux(session, 'copy-mode', '-t', session.tmuxName)
    await give(page, 'paste', [{ name: 'a.png', mimeType: 'image/png' }])
    const shell = () => rigTmux(session, 'capture-pane', '-p', '-J', '-t', session.tmuxName)
    await expect.poll(shell).toMatch(/\$ \/\S+\/photo-\w+\.png\s*$/)
    expect(shell()).not.toMatch(/denied|No such file/)
  })
})

test.describe('on a phone', () => {
  for (const name of ['chromium', 'webkit']) {
    test(`${name}: picked photos arrive in order, without the keyboard`, async ({ browser }) => {
      const own = name === 'webkit' ? await webkit.launch() : null
      try {
        const session = await launchFakeAgent()
        const page = await open(own ?? browser, session, PHONE)
        await expect(page.getByRole('button', { name: 'Add a photo' })).toBeInViewport({ ratio: 1 })
        const chooser = page.waitForEvent('filechooser')
        await page.getByRole('button', { name: 'Add a photo' }).tap()
        const gif = Buffer.from('R0lGODlhAQABAIAAAAAAAP///yH5BAEAAAAALAAAAAABAAEAAAIBRAA7', 'base64')
        await (await chooser).setFiles([picture('a.png'), picture('b.gif', 'image/gif', gif)])
        await expect(status(page)).toContainText('2 photos added')
        expect((await pastedPhotos(session, 2)).map((photo) => path.extname(photo))).toEqual(['.png', '.gif'])
        expect(await page.evaluate(() => document.activeElement?.matches('input, textarea'))).toBe(false)
      } finally {
        await own?.close()
      }
    })
  }

  test('what cannot be sent is explained, and nothing is pasted', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session, PHONE)
    const pick = async (file: ReturnType<typeof picture>, text: string) => {
      await picker(page).setInputFiles(file)
      await expect(status(page)).toContainText(text)
      await page.getByRole('button', { name: 'Dismiss' }).tap()
    }
    // A HEIC photo, which this browser cannot decode.
    await pick(picture('a.heic', 'image/heic', Buffer.from('ftypheic')), 'Save it as a JPEG or PNG first')
    await pick(picture('big.jpg', 'image/jpeg', Buffer.alloc(20 * 1024 * 1024 + 1)), 'larger than 20 MB')
    // The content decides, not the name.
    await pick(picture('fake.png', 'image/png', Buffer.from('#!/bin/sh')), 'not a PNG, JPEG, GIF or WebP picture')
    await page.route('**/terminal/photos', (route) => route.abort())
    await pick(picture('a.png'), 'Check the input box before you try again')
    await page.unroute('**/terminal/photos')
    await pastedPhotos(session, 0)

    await daemonApi().post(`/sessions/${session.id}/kill`)
    await expect(daemonApi().post(`/sessions/${session.id}/terminal/photos`, {})).rejects.toThrow('-> 409')
  })

  test('a picture agents cannot read is converted to a JPEG', async ({ browser }) => {
    const session = await launchFakeAgent()
    const page = await open(browser, session, PHONE)
    const bmp = Buffer.from('424d3a000000000000003600000028000000010000000100000001001800000000000400000000000000000000000000000000000000ff000000', 'hex')
    await picker(page).setInputFiles(picture('a.bmp', 'image/bmp', bmp))
    const [photo] = await pastedPhotos(session, 1)
    expect(path.extname(photo)).toBe('.jpg')
  })
})
