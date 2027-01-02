import { test, expect, type Page } from '@playwright/test'
import * as fs from 'node:fs'
import * as http from 'node:http'
import type { AddressInfo } from 'node:net'
import * as path from 'node:path'
import { fileURLToPath } from 'node:url'
import { makeRun } from './setup'
import { STATE_ENV } from './state'

// The agents' own settings, against a daemon of its own whose Claude and Codex are scripts that
// answer as the real ones do, and whose home is a folder of the run.

const INTERNAL = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '../../internal')
const SETTINGS = '{\n    "zeta": [1,2],\n    "env": {"MY_KEY": "SECRET"}\n}\n'
const CONFIG = '# mine\nmodel = "gpt-big" # why\n\n[mcp_servers.docs]\nurl = "https://docs.example/mcp?k=SECRET"\n'

test.use({ storageState: { cookies: [], origins: [] } })

let run: Awaited<ReturnType<typeof makeRun>>
let shared: string | undefined
let bin: string
const inHome = (...parts: string[]) => path.join(run.state.root, 'home', ...parts)
const read = (...parts: string[]) => fs.readFileSync(inHome(...parts), 'utf8')

test.beforeEach(async ({ context }) => {
  shared = process.env[STATE_ENV]
  bin = fs.mkdtempSync('/tmp/sessionbay-bin-')
  fs.symlinkSync(path.join(INTERNAL, 'agentconf/testdata/fake-claude.py'), path.join(bin, 'claude'))
  fs.symlinkSync(path.join(INTERNAL, 'hooks/testdata/fake-codex.py'), path.join(bin, 'codex'))
  const PATH = `${bin}:/usr/local/bin:/usr/bin:/bin`
  run = await makeRun(() => '', { PATH, SESSIONBAY_SESSION_PATH: PATH, SESSIONBAY_CONFIG: '' })
  fs.mkdirSync(inHome('.claude'))
  fs.mkdirSync(inHome('.codex'))
  fs.writeFileSync(inHome('.claude', 'settings.json'), SETTINGS)
  fs.writeFileSync(inHome('.codex', 'config.toml'), CONFIG)
  await context.addCookies(run.cookies)
})

test.afterEach(async () => {
  try {
    await run?.teardown()
  } finally {
    process.env[STATE_ENV] = shared
    fs.rmSync(bin, { recursive: true, force: true })
  }
})

const choose = (page: Page, agent: string) => page.getByRole('group', { name: 'Agent', exact: true }).getByRole('button', { name: agent }).click()
const shot = (page: Page, name: string) => (process.env.SESSIONBAY_SHOTS ? page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/${name}-${test.info().project.name}.png` }) : undefined)
const fits = (page: Page) => page.locator('main').evaluate((el) => el.scrollWidth - el.clientWidth)

test('the settings of both agents are changed in their own files, after a look at what changes', async ({ page }) => {
  await page.goto(run.state.baseURL + '/settings')
  await page.getByRole('navigation', { name: 'Settings' }).getByRole('link', { name: /^Agents(,|$)/ }).click()
  // None is chosen at first. Each has its own settings, and nothing of the other's.
  await expect(page.getByText('Choose an agent to see its settings.')).toBeVisible()
  await shot(page, 'own-none')
  await choose(page, 'Codex')
  await expect(page).toHaveURL(/\/settings\/agents\?agent=codex$/)
  await expect(page.getByLabel('Model, Codex', { exact: true })).toHaveValue('gpt-big')
  await expect(page.getByLabel(/, Claude Code$/)).toHaveCount(0)
  expect(await page.content()).not.toContain('SECRET')
  expect(await fits(page)).toBeLessThanOrEqual(0)

  await page.getByLabel('Subagents, Codex', { exact: true }).click()
  await page.getByLabel('docs in Codex').click()
  await page.getByLabel('Instructions of Codex').fill('Be brief.\n')
  await page.getByRole('button', { name: 'Close the settings of Codex' }).scrollIntoViewIfNeeded()
  await shot(page, 'own-codex')
  // Closed, it keeps the changes, and its button says so.
  await page.getByRole('button', { name: 'Close the settings of Codex' }).click()
  await expect(page).toHaveURL(/\/settings\/agents$/)
  await expect(page.getByRole('button', { name: 'Codex Edited' })).toHaveAttribute('aria-pressed', 'false')
  await expect(page.getByRole('button', { name: 'Review and save' })).toBeVisible()
  await shot(page, 'own-closed')
  await choose(page, 'Claude Code')
  await page.getByLabel('Subagents, Claude Code', { exact: true }).click()
  // Another model is typed below the list, which stays to go back to.
  const model = page.getByLabel('Model, Claude Code', { exact: true })
  await model.selectOption('Another model…')
  await page.getByLabel('Model, Claude Code, full name').fill('one-of-my-own')
  await shot(page, 'own-other')
  await model.selectOption('Haiku 5.5')
  await expect(page.getByLabel('Model, Claude Code, full name')).toHaveCount(0)
  await page.getByLabel('Instructions of Claude Code').fill('Be short.\n')
  expect(await fits(page)).toBeLessThanOrEqual(0)
  await page.getByRole('button', { name: 'Review and save' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog).toContainText('permissions.deny: add Agent')
  await expect(dialog).toContainText('mcp_servers.docs.enabled: true → false')
  expect(read('.claude', 'settings.json')).toBe(SETTINGS)
  if (process.env.SESSIONBAY_SHOTS) await page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/plan-${test.info().project.name}.png` })
  await dialog.getByRole('button', { name: 'Save' }).click()
  await expect(page.getByText('Unsaved changes')).toHaveCount(0)
  if (process.env.SESSIONBAY_SHOTS) await page.screenshot({ path: `${process.env.SESSIONBAY_SHOTS}/page-${test.info().project.name}.png`, fullPage: true })

  expect(read('.claude', 'settings.json')).toContain('"zeta": [1,2],\n    "env": {"MY_KEY": "SECRET"}')
  expect(JSON.parse(read('.claude', 'settings.json'))).toMatchObject({ model: 'haiku', permissions: { deny: ['Agent'] } })
  expect(read('.codex', 'config.toml')).toContain('# mine\nmodel = "gpt-big" # why')
  expect(read('.codex', 'config.toml')).toMatch(/enabled = false[^]*\[agents\]\nenabled = false/)
  expect([read('.claude', 'CLAUDE.md'), read('.codex', 'AGENTS.md')]).toEqual(['Be short.\n', 'Be brief.\n'])
  expect(fs.readdirSync(inHome('.codex')).filter((name) => name.startsWith('config.toml.bak.'))).toHaveLength(1)
})

test('a new session is offered the same models as the settings', async ({ page }) => {
  fs.mkdirSync(inHome('.config', 'sessionbay'), { recursive: true })
  fs.writeFileSync(inHome('.config', 'sessionbay', 'config.yaml'), 'permissions: ask\n')
  const listed: Record<string, string[]> = {}
  for (const [agent, name] of [['claude', 'Claude Code'], ['codex', 'Codex']]) {
    await page.goto(`${run.state.baseURL}/settings/agents?agent=${agent}`)
    const options = page.getByLabel(`Model, ${name}`, { exact: true }).locator('option')
    await expect(options.last()).toHaveText('Another model…')
    listed[agent] = (await options.allTextContents()).slice(1)
    expect(listed[agent].length).toBeGreaterThan(1)
  }
  await page.goto(run.state.baseURL + '/')
  await page.getByRole('button', { name: 'Choose the folder, the model and the first message' }).click()
  for (const [agent, own] of [['claude', 'The agent’s own (Opus 5.6)'], ['codex', /^The agent’s own \(GPT.Big\)$/]] as const) {
    await page.getByLabel('Agent', { exact: true }).selectOption(agent)
    const options = page.getByLabel('Model', { exact: true }).locator('option')
    await expect(options.first()).toHaveText(own)
    expect((await options.allTextContents()).slice(1)).toEqual(listed[agent])
  }
  await shot(page, 'launch-models')
})

test('an agent with a gateway is offered what the gateway lists', async ({ page }) => {
  const asked: string[] = []
  const gateway = http.createServer((request, response) => {
    asked.push(`${request.method} ${request.url} ${request.headers.authorization}`)
    response.end(JSON.stringify({ data: [{ id: 'claude-haiku-5-5' }, { id: 'team/fast-1', display_name: 'Fast One' }] }))
  })
  await new Promise<void>((done) => gateway.listen(0, '127.0.0.1', done))
  try {
    const env = { ANTHROPIC_BASE_URL: `http://127.0.0.1:${(gateway.address() as AddressInfo).port}`, ANTHROPIC_AUTH_TOKEN: 'SECRET', ANTHROPIC_API_KEY: '', ANTHROPIC_CUSTOM_HEADERS: '' }
    fs.writeFileSync(inHome('.claude', 'settings.json'), JSON.stringify({ env }))
    await page.goto(run.state.baseURL + '/settings/agents?agent=claude')
    const model = page.getByLabel('Model, Claude Code', { exact: true })
    await expect(model.locator('option')).toHaveText(['Default (Opus 5.6)', 'Haiku 5.5', 'Fast One', 'Another model…'])
    expect(asked).toEqual(['GET /v1/models?limit=1000 Bearer SECRET'])
    expect(await page.content()).not.toContain('SECRET')
    await shot(page, 'gateway-models')
  } finally {
    gateway.close()
  }
})

test('a file that somebody else changed is not overwritten, and a missing agent is not offered', async ({ page }) => {
  await page.goto(run.state.baseURL + '/settings/agents?agent=claude')
  await page.getByLabel('Model, Claude Code', { exact: true }).selectOption('Opus 5.6')
  await page.getByRole('button', { name: 'Review and save' }).click()
  await expect(page.getByRole('dialog')).toContainText('model: not set → "opus"')
  fs.writeFileSync(inHome('.claude', 'settings.json'), '{"zeta": 3}')
  await page.getByRole('dialog').getByRole('button', { name: 'Save' }).click()
  await expect(page.getByRole('alert')).toContainText('changed since this was shown')
  expect(read('.claude', 'settings.json')).toBe('{"zeta": 3}')

  fs.rmSync(path.join(bin, 'claude'))
  await page.getByRole('button', { name: 'Discard' }).click()
  await page.reload()
  await choose(page, 'Codex')
  await expect(page.getByLabel('Model, Codex', { exact: true })).toBeVisible()
  await expect(page.locator('main').getByText('Claude Code', { exact: true })).toHaveCount(0)
  // With a configuration it is no new install, which would open its setup here.
  fs.mkdirSync(inHome('.config', 'sessionbay'), { recursive: true })
  fs.writeFileSync(inHome('.config', 'sessionbay', 'config.yaml'), 'permissions: ask\n')
  await page.goto(run.state.baseURL + '/')
  await page.getByRole('button', { name: 'Choose the folder, the model and the first message' }).click()
  await expect(page.getByLabel('Agent', { exact: true }).locator('option')).toHaveText(['codex'])
})
