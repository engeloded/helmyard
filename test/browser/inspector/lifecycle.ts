import { execFileSync } from 'node:child_process'
import { readFile } from 'node:fs/promises'
import { join } from 'node:path'
import { devices, expect, type Browser, type FrameLocator, type Page, type WebSocket } from '../../../web/node_modules/@playwright/test/index.mjs'
import { inPane, pick, picker, sidebar } from '../../../web/e2e/tabs'

const runtimePath = '/api/browser/runtime'
const streamPath = '/api/browser/stream'
const inspectPath = '/api/browser/inspect'
const search = 'Search or start anything'

const socketPath = (socket: WebSocket) => new URL(socket.url()).pathname
const browserOption = (page: Page) => page.getByRole('option', { name: 'Browser', exact: true })
const address = (view: Page | FrameLocator) => view.getByRole('textbox', { name: 'URL', exact: true })

export function observeBrowserSockets(page: Page) {
  const sockets: WebSocket[] = []
  page.on('websocket', (socket) => {
    if ([streamPath, inspectPath].includes(socketPath(socket))) sockets.push(socket)
  })
  return sockets
}

export async function checkMobileBrowser(browser: Browser, storageState: string, baseURL: string, installed: boolean) {
  const { viewport, userAgent, isMobile, hasTouch } = devices['iPhone 13']
  const context = await browser.newContext({
    storageState, viewport, userAgent, isMobile, hasTouch,
  })
  try {
    const page = await context.newPage()
    const sockets = observeBrowserSockets(page)
    const runtime = page.waitForResponse((response) => response.url() === baseURL + runtimePath && response.ok())
    await page.goto(baseURL + '/browser')
    expect(await (await runtime).json()).toMatchObject({ installed, usable: installed })
    const status = page.getByRole('status').filter({ hasText: 'Browser is available on desktop.' })
    await expect(status).toBeVisible()
    await expect(status).toBeInViewport({ ratio: 1 })
    await expect(address(page)).toHaveCount(0)
    await page.getByRole('link', { name: 'Go to Overview' }).tap()
    await checkSearch(page, false)
    expect(sockets).toHaveLength(0)
    console.log(`Phone hides Browser in Search and gates the direct route (${installed ? 'installed' : 'removed'})`)
  } finally {
    await context.close()
  }
}

export async function checkRuntimeRemoval(page: Page, baseURL: string, dataDir: string, sockets: WebSocket[]) {
  const context = page.context()
  const workspace = await context.newPage()
  const workspaceSockets = observeBrowserSockets(workspace)
  await workspace.goto(baseURL + '/')
  await checkSearch(workspace, true)
  const firstURL = new URL(await address(page).inputValue())
  const secondURL = new URL(firstURL.pathname === '/next' ? '/' : '/next', firstURL)
  const openPane = async () => {
    await workspace.keyboard.press('Alt+Shift+KeyD')
    await pick(workspace, 'Browser')
    const pane = inPane(workspace, 'Browser')
    await expect(address(pane)).toBeEditable()
    await expect(address(pane)).toHaveValue('')
    await address(pane).fill(secondURL.href)
    await address(pane).press('Enter')
    await pane.getByRole('button', { name: 'Allow and open' }).click()
    await expect(address(pane)).toHaveValue(secondURL.href)
    await expect(address(page)).toHaveValue(firstURL.href)
    return pane
  }
  let pane = await openPane()
  const beforeReload = workspaceSockets.at(-1)!
  await workspace.reload()
  await expect(address(pane)).toHaveValue(secondURL.href)
  await expect.poll(() => workspaceSockets.at(-1)).not.toBe(beforeReload)
  expect(workspaceSockets.at(-1)?.url()).toBe(beforeReload.url())
  const closed = workspace.waitForResponse(response => new URL(response.url()).pathname === '/api/browser/pane/close')
  await address(pane).focus()
  await workspace.keyboard.press('Alt+Shift+KeyW')
  expect((await closed).ok()).toBe(true)
  await expect(address(pane)).toHaveCount(0)
  await expect(address(page)).toHaveValue(firstURL.href)
  await expect(page.getByTitle('Chromium DevTools')).toBeVisible()
  pane = await openPane()

  const settings = await context.newPage()
  await settings.goto(baseURL + '/settings/general#browser')
  await settings.getByRole('button', { name: 'Remove Chromium', exact: true }).click()
  const confirm = settings.getByRole('alertdialog', { name: 'Remove Chromium?' })

  // Playwright can lose the close event from a WebSocket whose frame was removed.
  const live = [...sockets.filter(socket => !socket.isClosed()), workspaceSockets.at(-1)!]
  expect(live.every(socket => !socket.isClosed())).toBe(true)
  expect(live.map(socketPath).sort()).toEqual([inspectPath, streamPath, streamPath])
  await expect(page.getByTitle('Chromium DevTools')).toBeVisible()
  if (process.platform === 'linux') await expect.poll(() => nativeChromiumPIDs(dataDir)).toHaveLength(1)
  const openCounts = [sockets.length, workspaceSockets.length]

  const removed = settings.waitForResponse((response) => response.url() === baseURL + runtimePath + '/remove' &&
    response.request().method() === 'POST')
  await confirm.getByRole('button', { name: 'Remove Chromium', exact: true }).click()
  expect((await removed).status()).toBe(202)
  await expect.poll(async () => (await (await settings.request.get(baseURL + runtimePath)).json())).toMatchObject({
    installed: false, usable: false, job: { action: 'remove', running: false },
  })
  await expect(settings.getByRole('button', { name: /^Install Chromium / })).toBeEnabled()
  await expect.poll(() => live.every((socket) => socket.isClosed())).toBe(true)
  await expect(page.getByTitle('Chromium DevTools')).toHaveCount(0)
  await expectRuntimeGate(page)
  await expectRuntimeGate(pane)

  // Reload the real workspace with the persisted Browser pane, then try a fresh direct URL.
  await workspace.reload()
  await expectRuntimeGate(pane)
  await expect(sidebar(workspace).getByRole('link', { name: 'Browser', exact: true })).toHaveCount(0)
  await checkSearch(workspace, false)
  await workspace.keyboard.press('Alt+Shift+KeyD')
  await expect(picker(workspace)).toBeFocused()
  await picker(workspace).fill('Browser')
  await expect(workspace.getByText('Nothing has that name.', { exact: true })).toBeVisible()
  await expect(browserOption(workspace)).toHaveCount(0)

  const direct = await context.newPage()
  const directSockets = observeBrowserSockets(direct)
  await direct.goto(baseURL + '/browser')
  await expectRuntimeGate(direct)
  expect([sockets.length, workspaceSockets.length]).toEqual(openCounts)
  expect(directSockets).toHaveLength(0)
  if (process.platform === 'linux') expect(await nativeChromiumPIDs(dataDir)).toEqual([])
  console.log('Removal closed native Browser and DevTools, gated open and restored panes, and hid Browser in desktop Search and the picker')
}

async function checkSearch(page: Page, offered: boolean) {
  await page.getByRole('button', { name: search }).click()
  const input = page.getByRole('combobox', { name: search })
  await input.fill('Overview')
  await expect(page.getByRole('option', { name: 'Overview', exact: true })).toBeVisible()
  await input.fill('Browser')
  if (offered) await expect(browserOption(page)).toBeVisible()
  else await expect(browserOption(page)).toHaveCount(0)
  await input.press('Escape')
  await expect(input).toHaveCount(0)
}

async function expectRuntimeGate(view: Page | FrameLocator) {
  await expect(view.getByRole('link', { name: 'Manage Chromium in Settings' })).toBeVisible()
  await expect(address(view)).toHaveCount(0)
}

async function nativeChromiumPIDs(dataDir: string) {
  const { pid } = JSON.parse(await readFile(join(dataDir, 'daemon.json'), 'utf8')) as { pid: number }
  let processes: string
  try {
    processes = execFileSync('ps', ['--ppid', String(pid), '-o', 'pid=,args='], { encoding: 'utf8' })
  } catch (error) {
    // procps exits with status 1 when the selected parent has no children.
    const { status, stdout, stderr } = error as { status?: number; stdout?: string; stderr?: string }
    if (status === 1 && stdout === '' && stderr === '') return []
    throw error
  }
  const privateProfiles = `--user-data-dir=${join(dataDir, 'browser', 'profiles')}/`
  return processes.trim().split('\n').map((line) => line.trim()).filter((line) => line.includes(privateProfiles))
    .map((line) => Number(line.split(/\s+/, 1)[0]))
}
