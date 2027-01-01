import { test, expect } from '@playwright/test'
import * as cp from 'node:child_process'
import { once } from 'node:events'
import * as fs from 'node:fs'
import * as os from 'node:os'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { makeRun } from './setup'

// Only Linux replaces the daemon's service manager with this fixture.
test.skip(process.platform !== 'linux', 'This fixture replaces systemd on Linux.')

const ROOT = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../..')
const FAKE = path.join(ROOT, 'web/e2e/fake-editor.mjs')
const PIN = /Version: "([\d.]+)"/.exec(fs.readFileSync(path.join(ROOT, 'internal/editor/pin.go'), 'utf8'))![1]
const NEXT = `1.${Number(PIN.split('.')[1]) + 1}.0`

let root: string
let run: Awaited<ReturnType<typeof makeRun>>
let publisher: cp.ChildProcess
const fixture = (name: string) => path.join(root, name)
const data = (...parts: string[]) => path.join(run.state.env.SESSIONBAY_DATA_DIR, 'editor', ...parts)
const inService = () => fs.readFileSync(fixture('editor.pid'), 'utf8')

const systemctl = () => `#!/usr/bin/python3
import os, re, signal, subprocess, sys
root, args = ${JSON.stringify(root)}, sys.argv[1:]
pidfile = os.path.join(root, "editor.pid")
socket = os.path.join(root, "run", "sessionbay-editor", "editor.sock")
def stop():
    try:
        pid = int(open(pidfile).read())
        cmd = open("/proc/%d/cmdline" % pid, "rb").read().split(b"\\0")
        if os.fsencode(socket) in cmd:
            os.kill(pid, signal.SIGTERM)
    except FileNotFoundError:
        pass
    for name in (pidfile, socket):
        if os.path.exists(name):
            os.remove(name)
if "is-system-running" in args:
    print("running")
elif "sessionbay-editor.service" in args and "is-active" in args:
    active = os.path.isfile(pidfile)
    print("active" if active else "inactive")
    sys.exit(0 if active else 3)
elif "sessionbay-editor.service" in args and "restart" in args:
    stop()
    os.makedirs(os.path.dirname(socket), 0o700, exist_ok=True)
    unit = open(os.path.join(os.environ["HOME"], ".config/systemd/user/sessionbay-editor.service")).read()
    profile = re.search(r'--server-data-dir "([^"]+)"', unit).group(1)
    is_unready = "/cli/${NEXT}/code" in unit and not profile.endswith("update-trial") and os.path.exists(os.path.join(root, "fail"))
    if is_unready:
        with open(os.path.join(profile, "data", "Machine", "settings.json"), "w") as settings:
            settings.write('{"editor.fontSize":99}')
        open(os.path.join(root, "candidate-wrote-settings"), "w").close()
    child = subprocess.Popen([${JSON.stringify(process.execPath)}, ${JSON.stringify(FAKE)}, socket, "503" if is_unready else "200"], stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, start_new_session=True)
    open(pidfile, "w").write(str(child.pid))
elif "sessionbay-editor.service" in args and ("disable" in args or "stop" in args):
    stop()
`

test.beforeAll(async () => {
  root = fs.mkdtempSync(path.join(os.tmpdir(), 'hy-ed-'))
  fs.mkdirSync(fixture('run'), { mode: 0o700 })
  fs.writeFileSync(fixture('systemctl'), systemctl(), { mode: 0o755 })
  cp.execFileSync('go', ['build', '-o', fixture('publisher'), './web/e2e/fixtures/editor-publisher.go'], { cwd: ROOT })
  const platform = process.arch === 'arm64' ? 'cli-linux-arm64' : 'cli-linux-x64'
  publisher = cp.spawn(fixture('publisher'), [root, NEXT, platform], { stdio: ['ignore', 'pipe', 'inherit'] })
  const [line] = await once(publisher.stdout!, 'data') as [Buffer]
  const origin = line.toString().trim()
  const bin = fixture('sessionbay')
  cp.execFileSync('go', ['build', '-ldflags', `-X github.com/engeloded/sessionbay/internal/daemon.editorPublisher=${origin}`, '-o', bin, './cmd/sessionbay'], { cwd: ROOT })
  const usual = process.env.SESSIONBAY_E2E_BIN
  process.env.SESSIONBAY_E2E_BIN = bin
  try {
    run = await makeRun(() => 'updates: { check: true }\n', {
      PATH: `${root}:/usr/local/bin:/usr/bin:/bin`, XDG_RUNTIME_DIR: fixture('run'), SSL_CERT_FILE: fixture('ca.pem'),
    })
    fs.mkdirSync(data('cli', PIN), { recursive: true, mode: 0o700 })
    fs.writeFileSync(data('cli', PIN, 'code'), '', { mode: 0o700 })
  } finally {
    if (usual === undefined) delete process.env.SESSIONBAY_E2E_BIN
    else process.env.SESSIONBAY_E2E_BIN = usual
  }
})

test.afterAll(async () => {
  try {
    await run?.teardown()
    if (root && fs.existsSync(fixture('editor.pid'))) {
      cp.execFileSync(fixture('systemctl'), ['--user', 'disable', '--now', 'sessionbay-editor.service'])
    }
  } finally {
    publisher?.kill('SIGTERM')
    if (root) fs.rmSync(root, { recursive: true, force: true })
  }
})

test('checks in the background and on demand, then confirms, rolls back and retries an exact Editor version', async ({ page, context }) => {
  test.setTimeout(90_000)
  await context.clearCookies()
  await context.addCookies(run.cookies)
  const { baseURL } = run.state
  await page.goto(baseURL + '/settings/general')
  const panel = page.getByRole('region', { name: 'VS Code in the browser' })
  const updateTitle = page.getByText(`VS Code ${NEXT} is available`, { exact: true })
  await panel.getByRole('checkbox', { name: /I accept the license/ }).click()
  await panel.getByRole('button', { name: 'Install VS Code', exact: true }).click()
  await expect(panel.getByText(`VS Code ${PIN} is installed`, { exact: false })).toBeVisible()
  const oldPID = inService()
  const settings = data('data', 'data', 'Machine', 'settings.json')
  fs.mkdirSync(path.dirname(settings), { recursive: true })
  fs.writeFileSync(settings, '{"editor.fontSize":18}')

  await expect(updateTitle).toBeVisible({ timeout: 35_000 })
  expect(fs.existsSync(fixture('checked'))).toBe(true)
  expect(fs.existsSync(fixture('requested'))).toBe(false)
  expect(inService()).toBe(oldPID)
  await page.getByRole('button', { name: 'Later', exact: true }).click()
  await expect(updateTitle).toHaveCount(0)
  fs.rmSync(fixture('checked'))
  await panel.getByRole('button', { name: 'Check for updates' }).click()
  await expect.poll(() => fs.existsSync(fixture('checked'))).toBe(true)
  await expect(updateTitle).toHaveCount(0)
  await expect(panel).toContainText(`VS Code ${NEXT} is available. You have ${PIN}.`)

  const confirm = panel.getByRole('group', { name: `Confirm VS Code ${NEXT} update` })
  await panel.getByRole('button', { name: `Update to ${NEXT}…`, exact: true }).click()
  await expect(confirm).toContainText(`Update VS Code from ${PIN} to ${NEXT}?`)
  await expect(confirm).toContainText('ends what runs in its terminals')
  await expect(confirm.getByRole('button', { name: `Update to ${NEXT}`, exact: true })).toBeDisabled()
  await confirm.getByRole('button', { name: 'Cancel' }).click()
  expect(fs.existsSync(fixture('requested'))).toBe(false)
  expect(inService()).toBe(oldPID)

  fs.writeFileSync(fixture('hold'), '')
  fs.writeFileSync(fixture('fail'), '')
  await panel.getByRole('button', { name: `Update to ${NEXT}…`, exact: true }).click()
  await confirm.getByRole('checkbox', { name: `I accept the license of VS Code Server ${NEXT}` }).click()
  await confirm.getByRole('button', { name: `Update to ${NEXT}`, exact: true }).click()
  await expect(panel.getByRole('status')).toContainText(`Downloading VS Code ${NEXT}`)
  expect(inService()).toBe(oldPID)
  fs.rmSync(fixture('hold'))
  await expect(panel.getByRole('alert')).toContainText(`Restored VS Code ${PIN}`, { timeout: 20_000 })
  expect(fs.existsSync(fixture('candidate-wrote-settings'))).toBe(true)
  await expect(panel.getByRole('link', { name: 'Open the editor' })).toBeVisible()
  expect(fs.readFileSync(settings, 'utf8')).toBe('{"editor.fontSize":18}')

  fs.rmSync(fixture('fail'))
  await panel.getByRole('button', { name: `Retry update to ${NEXT}…` }).click()
  await confirm.getByRole('checkbox', { name: `I accept the license of VS Code Server ${NEXT}` }).click()
  await confirm.getByRole('button', { name: `Update to ${NEXT}`, exact: true }).click()
  await expect(panel.getByRole('status')).toContainText(`VS Code was updated to ${NEXT}.`)
  await expect(panel).toContainText(`VS Code ${NEXT} is installed`)
  expect(fs.readFileSync(settings, 'utf8')).toBe('{"editor.fontSize":18}')
  await panel.getByRole('link', { name: 'Open the editor' }).click()
  await expect(page.frameLocator('iframe[title="VS Code"]').getByRole('heading', { name: 'Fake editor' })).toBeVisible()

  cp.execFileSync(fixture('systemctl'), ['--user', 'stop', 'sessionbay-editor.service'])
  fs.rmSync(fixture('requested'))
  await page.goto(baseURL + '/settings/general')
  await expect(panel).toContainText(`VS Code ${NEXT} is installed, but it does not run`)
  await panel.getByRole('button', { name: 'Repair VS Code', exact: true }).click()
  await expect.poll(async () => {
    const response = await page.request.get(baseURL + '/api/editor')
    const state = await response.json() as { version?: string; running?: boolean; job?: { running: boolean; error?: string } }
    return { version: state.version, running: state.running, jobRunning: state.job?.running, error: state.job?.error }
  }).toEqual({ version: NEXT, running: true, jobRunning: false, error: undefined })
  await expect(panel.getByRole('link', { name: 'Open the editor' })).toBeVisible()
  await expect(panel).toContainText(`VS Code ${NEXT} is installed`)
  expect(fs.existsSync(fixture('requested'))).toBe(false)
  expect(fs.existsSync(data('cli', PIN, 'code'))).toBe(false)
})
