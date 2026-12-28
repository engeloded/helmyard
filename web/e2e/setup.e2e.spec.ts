import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as net from 'node:net'
import * as os from 'node:os'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { startDaemon, stopDaemon } from './daemon'
import { makeRun } from './setup'
import { STATE_ENV } from './state'

// The setup of a new install, against a daemon of its own that has no configuration yet. Its Claude
// and Codex are scripts in a folder of the run, and its systemctl only notes the wish for a restart.

const FAKE_CODEX = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../internal/hooks/testdata/fake-codex.py')
const FAKE_SYSTEMCTL = `#!/usr/bin/python3
import json, os, sys
root = os.path.dirname(os.path.dirname(os.path.realpath(__file__)))
if "show" in sys.argv:
    print(json.load(open(os.path.join(root, "data", "daemon.json")))["pid"])
elif "restart" in sys.argv:
    open(os.path.join(root, "restart-wanted"), "w").close()
`

test.use({ storageState: { cookies: [], origins: [] } })

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined
let bin: string
const inRoot = (...parts: string[]) => path.join(run.state.root, ...parts)
const inHome = (...parts: string[]) => inRoot('home', ...parts)

test.beforeEach(async () => {
  shared = process.env[STATE_ENV]
  bin = fs.mkdtempSync('/tmp/helmyard-bin-')
  const PATH = `${path.join(bin, 'now')}:/usr/local/bin:/usr/bin:/bin`
  run = await makeRun((root) => {
    const own = path.join(root, 'bin')
    fs.mkdirSync(own)
    fs.writeFileSync(path.join(own, 'systemctl'), FAKE_SYSTEMCTL, { mode: 0o755 })
    fs.writeFileSync(path.join(own, 'claude'), '#!/bin/sh\nexit 1\n', { mode: 0o755 })
    fs.symlinkSync(FAKE_CODEX, path.join(own, 'codex'))
    fs.symlinkSync(own, path.join(bin, 'now'))
    return ''
  }, { PATH, HELMYARD_SESSION_PATH: PATH, HELMYARD_CONFIG: '' })
})

test.afterEach(async () => {
  try {
    await run?.teardown()
  } finally {
    process.env[STATE_ENV] = shared
    fs.rmSync(bin, { recursive: true, force: true })
  }
})

const step = (page: Page, name: string) => page.getByRole('region', { name })
async function restarted(ask: () => Promise<void>, address: string) {
  await ask()
  await expect.poll(() => fs.existsSync(inRoot('restart-wanted'))).toBe(true)
  await stopDaemon(run.state)
  await startDaemon(run.state, address)
}

test('a new install opens its setup, installs the hooks on a click and has Codex approve them', async ({ page, context }) => {
  await context.addCookies(run.cookies)
  fs.mkdirSync(inHome('.codex'))
  fs.writeFileSync(inHome('.codex', 'hooks.json'), '{"hooks": {"Stop": [{"hooks": [{"type": "command", "command": "other"}]}]}}\n')
  await page.goto(run.state.baseURL + '/')
  await expect(page.getByRole('heading', { level: 1, name: 'Setup' })).toBeVisible()
  await expect(step(page, 'Agents')).toContainText('Claude Code')
  expect(await page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
  const next = () => page.getByRole('button', { name: 'Next' }).click()
  const fits = () => expect.poll(() => page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)).toBeLessThanOrEqual(0)
  for (const name of ['Permissions', 'Projects', 'Alerts']) {
    await next()
    await expect(step(page, name)).toBeVisible()
    await fits()
  }
  await next()
  await expect(step(page, 'After a reboot').getByRole('radio', { name: /^Resume \(recommended\)/ })).toBeChecked()
  await page.getByRole('radio', { name: /^Resume and go on/ }).check()
  await expect(page.getByLabel('Prompt to go on with')).not.toBeEmpty()
  await fits()
  await next()
  // Nothing was installed by itself.
  expect(fs.existsSync(inHome('.claude'))).toBe(false)
  await expect(step(page, 'Hooks and VS Code')).toContainText('hook codex')
  await expect(page.getByRole('button', { name: 'Install VS Code' })).toBeDisabled()
  await page.getByRole('button', { name: 'Install hooks' }).click()
  await page.getByRole('button', { name: 'Approve in Codex' }).click()
  await expect(page.getByText('The hooks are in place')).toBeVisible()
  expect(fs.readFileSync(inHome('.claude', 'settings.json'), 'utf8')).toContain('helmyard-hook')
  expect(fs.readFileSync(inHome('.codex', 'hooks.json'), 'utf8')).toContain('[{"type": "command", "command": "other"}]')
  const trust = fs.readFileSync(inHome('.codex', 'config.toml'), 'utf8')
  expect(trust.match(/trusted_hash/g)).toHaveLength(2)
  expect(trust).not.toContain('stop:0:0')
  await next()
  await expect(step(page, 'This machine')).toContainText('--addr')
  await page.getByRole('textbox', { name: /^Shell/ }).fill('bash --norc')
  await fits()
  await next()
  await restarted(() => page.getByRole('button', { name: 'Finish' }).click(), new URL(run.state.apiURL).host)
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached({ timeout: 20_000 })
  const written = fs.readFileSync(inHome('.config', 'helmyard', 'config.yaml'), 'utf8')
  expect(written).toContain('recovery:\n  default: continue\n')
  expect(written).toContain('shell: [bash, --norc]\n')

  // It does not open again by itself, and the Settings lead back. All is well with the hooks.
  await page.goto(run.state.baseURL + '/settings')
  await expect(page.getByRole('link', { name: 'Open the setup' })).toBeVisible()
  await page.getByRole('link', { name: 'Hooks', exact: true }).click()
  await expect(page.getByText('The hooks of Claude Code and Codex are installed.')).toBeVisible()
  fs.rmSync(inHome('.claude', 'settings.json'))
  await page.reload()
  await expect(page.getByRole('button', { name: 'Install hooks' })).toBeVisible()
  await page.goto(run.state.baseURL + '/settings')
  await expect(page.getByRole('link', { name: 'Hooks, To do' })).toBeVisible()
  await page.getByRole('link', { name: 'Open the setup' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Setup' })).toBeVisible()
})

test('a setup at which the page was loaded can be left', async ({ page, context }) => {
  await context.addCookies(run.cookies)
  await page.goto(run.state.baseURL + '/setup')
  await expect(step(page, 'Agents')).toContainText('Claude Code')
  await page.getByRole('button', { name: 'Skip the setup' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached()
  await expect(page.getByRole('heading', { level: 1, name: 'Setup' })).toBeHidden()
})

const freePort = () =>
  new Promise<number>((done) => {
    const server = net.createServer().listen(0, '127.0.0.1', () => {
      const { port } = server.address() as net.AddressInfo
      server.close(() => done(port))
    })
  })

test('the address can be opened to the network, where a browser still has to log in', async ({ page, context }) => {
  const ip = Object.values(os.networkInterfaces()).flat().find((one) => one?.family === 'IPv4' && !one.internal)?.address
  test.skip(!ip, 'this machine is on no network')
  const port = await freePort()
  const file = inHome('.config', 'helmyard', 'config.yaml')
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, `listen: 127.0.0.1:${port}\n`)
  await stopDaemon(run.state)
  await startDaemon(run.state, '')
  expect(new URL(run.state.apiURL).port).toBe(String(port))
  const links = () => (JSON.parse(cp.execFileSync(run.state.bin, ['login', '--json'], { env: run.state.env }).toString()) as { links: string[] }).links
  const logIn = async (link: string) => {
    await page.goto(link)
    await page.getByRole('button', { name: 'Log in' }).click()
  }
  expect(links()).toHaveLength(1)
  await logIn(links()[0])
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached()
  await page.goto(new URL('/setup', links()[0]).href)
  await expect(step(page, 'Agents')).toContainText('Claude Code')
  for (let i = 0; i < 6; i++) await page.getByRole('button', { name: 'Next' }).click()
  await page.getByRole('radio', { name: /Everyone/ }).check()
  await expect(page.getByRole('note')).toContainText('plain HTTP')
  await page.getByRole('button', { name: 'Next' }).click()
  await restarted(() => page.getByRole('button', { name: 'Finish' }).click(), '')
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached({ timeout: 20_000 })
  expect(fs.readFileSync(file, 'utf8')).toBe(`listen: "0.0.0.0:${port}"\n`)

  await context.clearCookies()
  const there = links().find((link) => link.startsWith(`http://${ip}:${port}/`))
  expect(there).toBeTruthy()
  const asked = await page.request.get(`http://${ip}:${port}/api/config`)
  expect(asked.status()).toBe(401)
  await logIn(there!)
  await expect(page.getByRole('heading', { level: 1, name: 'Sessions' })).toBeAttached()
  await page.goto(`http://${ip}:${port}/settings/network`)
  await expect(page.getByRole('radio', { name: /Everyone/ })).toBeChecked()
  await expect(page.getByLabel('Port', { exact: true })).toHaveValue(String(port))
})
