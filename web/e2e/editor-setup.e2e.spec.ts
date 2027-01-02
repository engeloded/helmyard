import { test, expect } from '@playwright/test'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { makeRun } from './setup'
import { STATE_ENV } from './state'

// VS Code installed and removed from the Settings, by the daemon's own code. Nothing of Microsoft's
// is run or downloaded: the program is in its folder already, as after a download, and systemctl is a
// script that starts the stand-in (fake-editor.mjs) in place of the service.

// Only Linux replaces the daemon's service manager with this fixture.
test.skip(process.platform !== 'linux', 'This fixture replaces systemd on Linux.')

const FAKE = path.join(path.dirname(fileURLToPath(import.meta.url)), 'fake-editor.mjs')
/** The version that the program pins. */
const VERSION = /Version: "([\d.]+)"/.exec(fs.readFileSync(new URL('../../internal/editor/pin.go', import.meta.url), 'utf8'))![1]
const systemctl = (root: string) => `#!/usr/bin/python3
import os, signal, subprocess, sys
root, args = ${JSON.stringify(root)}, sys.argv[1:]
pid = os.path.join(root, "editor.pid")
socket = os.path.join(root, "run", "sessionbay-editor", "editor.sock")
if "is-system-running" in args:
    print("running")
elif "sessionbay-editor.service" in args and "restart" in args:
    os.makedirs(os.path.dirname(socket), 0o700, exist_ok=True)
    child = subprocess.Popen([${JSON.stringify(process.execPath)}, ${JSON.stringify(FAKE)}, socket], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
    open(pid, "w").write(str(child.pid))
elif "sessionbay-editor.service" in args and "disable" in args:
    os.kill(int(open(pid).read()), signal.SIGTERM)
    os.remove(pid)
    os.remove(socket)
`

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined
let bin: string
const inData = (...parts: string[]) => path.join(run.state.env.SESSIONBAY_DATA_DIR, 'editor', ...parts)

test.beforeAll(async () => {
  shared = process.env[STATE_ENV]
  bin = fs.mkdtempSync(path.join(os.tmpdir(), 'hy-bin-'))
  fs.mkdirSync(path.join(bin, 'run'), { mode: 0o700 })
  fs.writeFileSync(path.join(bin, 'systemctl'), systemctl(bin), { mode: 0o755 })
  run = await makeRun(() => 'updates: { check: false }\n', { PATH: `${bin}:/usr/local/bin:/usr/bin:/bin`, XDG_RUNTIME_DIR: path.join(bin, 'run') })
  fs.mkdirSync(inData('cli', VERSION), { recursive: true, mode: 0o700 })
  fs.writeFileSync(inData('cli', VERSION, 'code'), '', { mode: 0o700 })
})

test.afterAll(async () => {
  try {
    const pid = path.join(bin, 'editor.pid')
    if (fs.existsSync(pid)) process.kill(Number(fs.readFileSync(pid, 'utf8')), 'SIGKILL')
    await run?.teardown()
  } finally {
    if (shared !== undefined) process.env[STATE_ENV] = shared
    fs.rmSync(bin, { recursive: true, force: true })
  }
})

test('VS Code is installed from the Settings once its license is accepted, opens, and is removed', async ({ page, context }) => {
  await context.clearCookies()
  await context.addCookies(run.cookies)
  const { baseURL } = run.state
  await page.goto(baseURL + '/settings/general')
  const panel = page.getByRole('region', { name: 'VS Code in the browser' })
  await expect(panel.getByRole('link', { name: 'Read Microsoft’s license' })).toHaveAttribute('href', 'https://aka.ms/vscode-server-license')
  await expect(panel.getByRole('button', { name: 'Install VS Code' })).toBeDisabled()
  await expect(page.getByRole('link', { name: 'Editor', exact: true })).toHaveCount(0)
  expect((await page.request.post(baseURL + '/api/editor/install', { headers: { Origin: baseURL }, data: { version: VERSION } })).status()).toBe(400)
  expect(fs.existsSync(inData('installed.json'))).toBe(false)

  await panel.getByRole('checkbox', { name: /I accept the license/ }).click()
  await panel.getByRole('button', { name: 'Install VS Code' }).click()
  await panel.getByRole('link', { name: 'Open the editor' }).click()
  const frame = page.frameLocator('iframe[title="VS Code"]')
  await expect(frame.getByRole('heading', { name: 'Fake editor' })).toBeVisible()
  expect((JSON.parse(fs.readFileSync(inData('installed.json'), 'utf8')) as { license: { version: string } }).license.version).toBe(VERSION)

  await page.goto(baseURL + '/settings/general')
  await panel.getByRole('button', { name: 'Remove VS Code…' }).click()
  await panel.getByRole('button', { name: 'Remove', exact: true }).click()
  await expect(panel.getByRole('button', { name: 'Install VS Code' })).toBeDisabled()
  await expect(page.getByRole('link', { name: 'Editor', exact: true })).toHaveCount(0)
  expect(fs.existsSync(inData('installed.json'))).toBe(false)
  expect(fs.existsSync(inData('data'))).toBe(true) // the settings stay
})
