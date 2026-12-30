import { test, expect, type Page } from '@playwright/test'
import * as cp from 'node:child_process'
import * as fs from 'node:fs'
import * as https from 'node:https'
import * as http from 'node:http'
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
/** Pictures of a state in both themes, for who looks at the change. */
async function shot(page: Page, name: string) {
  const folder = process.env.HELMYARD_SHOTS
  if (!folder) return
  const width = page.viewportSize()!.width
  for (const mode of ['dark', 'light']) {
    await page.evaluate((mode) => (document.documentElement.className = mode), mode)
    await page.screenshot({ path: `${folder}/${name}-${width}-${mode}.png`, animations: 'disabled' })
  }
  await page.evaluate(() => (document.documentElement.className = 'dark'))
}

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
  const devices = step(page, 'Other devices')
  await expect(devices.getByRole('radio', { name: /^Not now/ })).toBeChecked()
  await fits()
  await shot(page, 'setup-devices')
  await devices.getByRole('radio', { name: /^Tailscale/ }).check()
  await next()
  await expect(step(page, 'Finish')).toContainText('Then: set up Tailscale')
  await shot(page, 'setup-finish')
  await restarted(() => page.getByRole('button', { name: 'Finish' }).click(), new URL(run.state.apiURL).host)
  // The guided steps of the way that was chosen.
  await expect(page).toHaveURL(/\/settings\/remote$/, { timeout: 20_000 })
  const address = page.getByRole('region', { name: 'Address' })
  await expect(address.getByRole('radio', { name: /^Tailscale/ })).toBeChecked()
  await expect(address).toContainText('Sign this computer in to Tailscale')
  await shot(page, 'setup-then-remote')
  // Taken once: a page that is loaded anew asks Tailscale nothing.
  await page.reload()
  await expect(address.getByRole('radio', { name: /^Tailscale/ })).not.toBeChecked()
  const written = fs.readFileSync(inHome('.config', 'helmyard', 'config.yaml'), 'utf8')
  expect(written).toContain('recovery:\n  default: continue\n')
  expect(written).toContain('shell: [bash, --norc]\n')

  // It does not open again by itself, and the Settings lead back. All is well with the hooks.
  await page.goto(run.state.baseURL + '/settings')
  await expect(page.getByRole('link', { name: 'Open the setup' })).toBeVisible()
  await page.getByRole('link', { name: 'Agents', exact: true }).click()
  const hooks = page.getByRole('region', { name: 'Agent hooks' })
  await expect(hooks.getByText('The hooks of Claude Code and Codex are installed.')).toBeVisible()
  await page.goto(run.state.baseURL + '/settings/hooks')
  await expect(page).toHaveURL(/\/settings\/agents#agent-hooks$/)
  await expect(hooks).toBeVisible()
  await fits()
  fs.rmSync(inHome('.claude', 'settings.json'))
  await page.reload()
  await expect(page.getByRole('button', { name: 'Install hooks' })).toBeVisible()
  await page.goto(run.state.baseURL + '/settings')
  await expect(page.getByRole('link', { name: 'Agents, To do' })).toBeVisible()
  await page.getByRole('link', { name: 'Open the setup' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Setup' })).toBeVisible()
})

test('a setup at which the page was loaded can be left', async ({ page, context }) => {
  await context.addCookies(run.cookies)
  await page.goto(run.state.baseURL + '/setup')
  await expect(step(page, 'Agents')).toContainText('Claude Code')
  await page.getByRole('button', { name: 'Skip the setup' }).click()
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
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
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
  await page.goto(new URL('/setup', links()[0]).href)
  await expect(step(page, 'Agents')).toContainText('Claude Code')
  for (let i = 0; i < 6; i++) await page.getByRole('button', { name: 'Next' }).click()
  await page.getByRole('radio', { name: /Everyone/ }).check()
  await expect(page.getByRole('note')).toContainText('plain HTTP')
  await page.getByRole('button', { name: 'Next' }).click()
  await page.getByRole('button', { name: 'Next' }).click()
  await restarted(() => page.getByRole('button', { name: 'Finish' }).click(), '')
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached({ timeout: 20_000 })
  expect(fs.readFileSync(file, 'utf8')).toBe(`listen: "0.0.0.0:${port}"\n`)

  await context.clearCookies()
  const there = links().find((link) => link.startsWith(`http://${ip}:${port}/`))
  expect(there).toBeTruthy()
  const asked = await page.request.get(`http://${ip}:${port}/api/config`)
  expect(asked.status()).toBe(401)
  await logIn(there!)
  await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
  await page.goto(`http://${ip}:${port}/settings/network`)
  await expect(page.getByRole('radio', { name: /Everyone/ })).toBeChecked()
  await expect(page.getByLabel('Port', { exact: true })).toHaveValue(String(port))
})

const NAME = 'helmyard.example.com'

/** An https proxy on this computer, as the user's own would be: it passes the Host on unchanged. */
async function proxyTo(port: number, folder: string, previewHost?: string) {
  const [key, cert] = [path.join(folder, 'key.pem'), path.join(folder, 'cert.pem')]
  cp.execFileSync('openssl', ['req', '-x509', '-newkey', 'rsa:2048', '-nodes', '-days', '1', '-subj', `/CN=${NAME}`, '-keyout', key, '-out', cert], { stdio: 'ignore' })
  const server = https.createServer({ key: fs.readFileSync(key), cert: fs.readFileSync(cert) }, (asked, answer) => {
    if (previewHost && asked.headers.host === previewHost) {
      answer.writeHead(200, { 'Content-Type': 'text/html' }).end('<h1>Secure preview</h1>')
      return
    }
    const on = http.request({ host: '127.0.0.1', port, path: asked.url, method: asked.method, headers: asked.headers }, (got) => {
      answer.writeHead(got.statusCode!, got.headers)
      got.pipe(answer)
    })
    on.on('error', () => answer.writeHead(502).end())
    asked.pipe(on)
  })
  server.on('upgrade', (asked, socket, head) => {
    const on = net.connect(port, '127.0.0.1', () => {
      const headers = asked.rawHeaders.reduce((all, word, i) => all + word + (i % 2 ? '\r\n' : ': '), '')
      on.write(`${asked.method} ${asked.url} HTTP/1.1\r\n${headers}\r\n`)
      on.write(head)
      on.pipe(socket).pipe(on)
    })
    on.on('error', () => socket.destroy())
    socket.on('error', () => on.destroy())
  })
  await new Promise<void>((done) => server.listen(0, '127.0.0.1', done))
  const close = () => {
    server.closeAllConnections()
    server.close()
  }
  return { port: (server.address() as net.AddressInfo).port, close }
}

for (const from of ['Home', 'the Settings']) test(`logged in at the https address, one button on ${from} closes the plain one`, async ({ browser }, info) => {
  const where = from === 'Home' ? '' : 'settings/remote'
  const ip = Object.values(os.networkInterfaces()).flat().find((one) => one?.family === 'IPv4' && !one.internal)?.address
  test.skip(!ip, 'this machine is on no network')
  const port = await freePort()
  const file = inHome('.config', 'helmyard', 'config.yaml')
  fs.mkdirSync(path.dirname(file), { recursive: true })
  fs.writeFileSync(file, `# mine\nlisten: 0.0.0.0:${port}\n`)
  fs.writeFileSync(path.join(run.state.env.HELMYARD_DATA_DIR, 'remote.json'), JSON.stringify({ version: 1, way: 'other', origin: `https://${NAME}` }))
  await stopDaemon(run.state)
  await startDaemon(run.state, '')
  const proxy = await proxyTo(port, inRoot())
  // A browser of its own, which finds the name at the proxy.
  const own = await browser.browserType().launch({ args: [`--host-resolver-rules=MAP ${NAME}:443 127.0.0.1:${proxy.port}`, '--no-proxy-server'] })
  try {
    const { viewport, userAgent, isMobile, hasTouch } = info.project.use
    const page = await (await own.newContext({ viewport, userAgent, isMobile, hasTouch, ignoreHTTPSErrors: true, serviceWorkers: 'block' })).newPage()
    const { code } = JSON.parse(cp.execFileSync(run.state.bin, ['login', '--json'], { env: run.state.env }).toString()) as { code: string }
    await page.goto(`https://${NAME}/login#code=${code}`)
    await page.getByRole('button', { name: 'Log in' }).click()
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
    const card = page.getByRole('region', { name: 'Plain address' })
    const fits = () => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)
    await expect(card).toContainText(`plain http at port ${port}.`)
    await expect(card).toContainText(`https://${NAME} and the computer that runs Helmyard lead here`)
    expect(await fits()).toBe(true)
    await shot(page, 'close-home')
    await page.goto(`https://${NAME}/settings/remote`)
    await expect(card).toBeVisible()
    await expect(card.getByRole('button', { name: 'Not now' })).toHaveCount(0)
    expect(await fits()).toBe(true)
    await shot(page, 'close-settings')
    await page.goto(`https://${NAME}/${where}`)
    expect((await fetch(`http://${ip}:${port}/api/healthz`)).ok).toBe(true)

    await card.getByRole('button', { name: 'Close the plain address' }).click()
    await expect(card).toContainText('Helmyard restarts')
    await shot(page, `close-restarting${where && '-settings'}`)
    await restarted(async () => {}, '')
    await expect(page.getByText('The plain address is closed', { exact: true })).toBeVisible({ timeout: 20_000 })
    await expect(card).toHaveCount(0)
    // The written file is taken for the page's own, so nothing asks to undo the close.
    await expect(page.getByRole('button', { name: 'Keep my text' })).toHaveCount(0)
    await expect(page.getByText(/unsaved changes/i)).toHaveCount(0)
    await shot(page, `close-done${where && '-settings'}`)
    expect(fs.readFileSync(file, 'utf8')).toBe(`# mine\nlisten: "127.0.0.1:${port}"\n`)
    await expect(fetch(`http://${ip}:${port}/api/healthz`)).rejects.toThrow()
    await page.goto(`https://${NAME}/`)
    await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
    await expect(card).toHaveCount(0)
  } finally {
    await own.close()
    proxy.close()
  }
})

test('Browser loads a bare HTTPS hostname behind a TLS proxy and opens an HTTP site externally', async ({ browser }, info) => {
  const previewHost = 'preview.example.com'
  const plainHost = 'plain.example.com'
  fs.writeFileSync(path.join(run.state.env.HELMYARD_DATA_DIR, 'remote.json'), JSON.stringify({ version: 1, way: 'other', origin: `https://${NAME}` }))
  await stopDaemon(run.state)
  await startDaemon(run.state, '127.0.0.1:0')
  const proxy = await proxyTo(Number(new URL(run.state.apiURL).port), inRoot(), previewHost)
  const plain = http.createServer((_asked, answer) => {
    answer.writeHead(200, { 'Content-Type': 'text/html' }).end('<h1>Plain preview</h1>')
  })
  try {
    await new Promise<void>((done, fail) => plain.once('error', fail).listen(0, '127.0.0.1', done))
    const rules = [NAME, previewHost].map((host) => `MAP ${host}:443 127.0.0.1:${proxy.port}`)
    rules.push(`MAP ${plainHost}:80 127.0.0.1:${(plain.address() as net.AddressInfo).port}`)
    const own = await browser.browserType().launch({ args: [`--host-resolver-rules=${rules.join(',')}`, '--no-proxy-server'] })
    try {
      const { viewport, userAgent, isMobile, hasTouch } = info.project.use
      const page = await own.newPage({ viewport, userAgent, isMobile, hasTouch, ignoreHTTPSErrors: true, serviceWorkers: 'block' })
      const { code } = JSON.parse(cp.execFileSync(run.state.bin, ['login', '--json'], { env: run.state.env }).toString()) as { code: string }
      await page.goto(`https://${NAME}/login#code=${code}`)
      await page.getByRole('button', { name: 'Log in' }).click()
      await expect(page.getByRole('heading', { level: 1, name: 'Overview' })).toBeAttached()
      await page.goto(`https://${NAME}/browser`)

      const urlBar = page.getByRole('textbox', { name: 'URL', exact: true })
      const embedded = page.frameLocator('iframe[title="Embedded website"]').frameLocator('iframe')
      await urlBar.fill(previewHost)
      await urlBar.press('Enter')
      await expect(urlBar).toHaveValue(`https://${previewHost}/`)
      await expect(embedded.getByRole('heading', { name: 'Secure preview' })).toBeVisible()

      const mixedContent = page.waitForEvent('console', {
        predicate: (message) => message.text().includes('Mixed Content:') && message.text().includes(plainHost),
      })
      await urlBar.fill(`http://${plainHost}`)
      await urlBar.press('Enter')
      await mixedContent
      await expect(page.getByText('Your browser may block HTTP previews when Helmyard is open over HTTPS.')).toBeVisible()
      const popup = page.waitForEvent('popup')
      await page.getByRole('link', { name: 'Open in external browser' }).click()
      await expect((await popup).getByRole('heading', { name: 'Plain preview' })).toBeVisible()
    } finally {
      await own.close()
    }
  } finally {
    plain.closeAllConnections()
    plain.close()
    proxy.close()
  }
})
